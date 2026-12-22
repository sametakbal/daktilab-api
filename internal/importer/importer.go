package importer

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"
	"golang.org/x/text/unicode/norm"
)

const (
	minLen = 2
	maxLen = 20
)

var letterPatterns = map[string]*regexp.Regexp{
	"tr": regexp.MustCompile(`^[a-zçğıöşü]+$`),
	"en": regexp.MustCompile(`^[a-z]+$`),
}

// Run streams a one-word-per-line file into PostgreSQL via COPY into a temp table,
// deduplicating in SQL so even multi-million word files use constant ~32 MB RAM.
func Run(ctx context.Context, pool *pgxpool.Pool, lang, filePath string) error {
	re, ok := letterPatterns[lang]
	if !ok {
		return fmt.Errorf("usage: import-words <tr|en> <file>")
	}

	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer f.Close()

	lower := cases.Lower(language.English)
	if lang == "tr" {
		lower = cases.Lower(language.Turkish)
	}

	start := time.Now()
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, `create temp table tmp_words (word text not null) on commit drop`); err != nil {
		return err
	}

	src := &wordCopySource{
		sc:    bufio.NewScanner(f),
		lower: lower,
		re:    re,
	}
	// Support very long lines without failing.
	src.sc.Buffer(make([]byte, 64*1024), 1024*1024)

	copied, err := tx.CopyFrom(ctx, pgx.Identifier{"tmp_words"}, []string{"word"}, src)
	if err != nil {
		return fmt.Errorf("copy words: %w", err)
	}
	fmt.Printf("%s: %d valid lines streamed, deduplicating in Postgres...\n", lang, copied)

	if _, err := tx.Exec(ctx, `delete from words where lang = $1`, lang); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `
		insert into words (lang, n, word)
		select $1, row_number() over ()::int, d.word
		from (select distinct word from tmp_words) d`, lang)
	if err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}

	fmt.Printf("%s: %d unique words imported in %s\n", lang, tag.RowsAffected(), time.Since(start).Round(time.Millisecond))
	return nil
}

type wordCopySource struct {
	sc      *bufio.Scanner
	lower   cases.Caser
	re      *regexp.Regexp
	current string
	err     error
}

func (s *wordCopySource) Next() bool {
	for s.sc.Scan() {
		raw := strings.TrimSpace(s.sc.Text())
		if raw == "" {
			continue
		}
		w := s.lower.String(norm.NFC.String(raw))
		n := utf8.RuneCountInString(w)
		if n >= minLen && n <= maxLen && s.re.MatchString(w) {
			s.current = w
			return true
		}
	}
	s.err = s.sc.Err()
	return false
}

func (s *wordCopySource) Values() ([]any, error) {
	return []any{s.current}, nil
}

func (s *wordCopySource) Err() error {
	return s.err
}
