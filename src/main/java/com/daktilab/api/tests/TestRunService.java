package com.daktilab.api.tests;

import java.math.BigDecimal;
import java.time.LocalDate;
import java.time.ZoneOffset;
import java.util.List;
import java.util.Set;
import java.util.UUID;

import com.daktilab.api.words.WordRepository;
import org.springframework.http.HttpStatus;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.stereotype.Service;
import org.springframework.transaction.annotation.Transactional;
import org.springframework.web.server.ResponseStatusException;

/**
 * Ranked one-minute tests. {@link #start} picks the passage and stamps the start time on the server;
 * {@link #finish} scores what was typed against that passage and updates the leaderboard.
 */
@Service
public class TestRunService {

	public static final Set<String> LANGS = Set.of("tr", "en");

	public static final Set<String> LAYOUTS = Set.of("tr-q", "tr-f", "en-us");

	private static final int PASSAGE_CHARS = 2500;

	private static final int MIN_PASSAGE_CHARS = 200;

	private static final int MAX_SCORE = 250;

	public record Run(UUID id, String text) {
	}

	private final JdbcClient db;

	public TestRunService(JdbcClient db) {
		this.db = db;
	}

	@Transactional
	public Run start(UUID uid, String lang, String layout) {
		if (!LANGS.contains(lang) || !LAYOUTS.contains(layout)) throw bad("Invalid language or layout");
		requireProfile(uid);

		db.sql("delete from test_runs where user_id = ? and started_at < now() - interval '1 day'").param(uid).update();

		// ~2500 characters of distinct random words the layout can type (en-us has no Turkish letters).
		List<String> pool = db.sql("""
				with picks as materialized (
				  select 1 + floor(random() * b.mx)::int as n
				  from (select max(n) as mx from words where lang = :lang) b, generate_series(1, :count)
				  where b.mx is not null
				)
				select w.word from (select distinct w.word from picks p join words w on w.lang = :lang and w.n = p.n) w
				where :layout <> 'en-us' or w.word ~ '^[a-z]+$'
				order by random()""")
			.param("lang", lang)
			.param("layout", layout)
			.param("count", WordRepository.MAX_COUNT)
			.query(String.class)
			.list();

		StringBuilder text = new StringBuilder();
		for (String w : pool) {
			if (text.length() >= PASSAGE_CHARS) break;
			if (!text.isEmpty()) text.append(' ');
			text.append(w);
		}
		if (text.length() < MIN_PASSAGE_CHARS) throw bad("Not enough words for this language");

		UUID id = db.sql("insert into test_runs (user_id, lang, layout, passage) values (?, ?, ?, ?) returning id")
			.params(uid, lang, layout, text.toString())
			.query(UUID.class)
			.single();
		return new Run(id, text.toString());
	}

	@Transactional
	public int finish(UUID uid, UUID runId, String typed, double accuracy) {
		record Row(String layout, String passage, boolean finished, double elapsedSeconds) {
		}
		Row r = db.sql("""
				select layout, passage, finished_at is not null as finished,
				       extract(epoch from now() - started_at)::float8 as elapsed_seconds
				from test_runs where id = ? and user_id = ? for update""")
			.params(runId, uid)
			.query(Row.class)
			.optional()
			.orElseThrow(() -> new ResponseStatusException(HttpStatus.NOT_FOUND, "Unknown test"));

		if (r.finished()) throw new ResponseStatusException(HttpStatus.CONFLICT, "Test already submitted");
		// The client clock only runs while typing (and pauses when the window loses focus),
		// so real elapsed time can only be longer than the 60 s limit, never shorter.
		if (r.elapsedSeconds() < 59) throw bad("Test finished too early");
		if (r.elapsedSeconds() > 2 * 60 * 60) throw bad("Test expired");
		if (typed.length() > r.passage().length()) throw bad("Typed text is longer than the passage");

		int score = Scoring.correctWords(r.passage(), typed);
		if (score > MAX_SCORE) throw bad("Implausible score");
		BigDecimal acc = BigDecimal.valueOf(Math.clamp(Double.isFinite(accuracy) ? accuracy : 0, 0, 100));
		LocalDate today = LocalDate.now(ZoneOffset.UTC);

		db.sql("update test_runs set finished_at = now(), score = ? where id = ?").params(score, runId).update();
		db.sql("insert into daily_test_scores (user_id, layout, test_date, wpm, accuracy) values (?, ?, ?, ?, ?)")
			.params(uid, r.layout(), today, score, acc)
			.update();
		db.sql("""
				insert into personal_bests (user_id, layout, best_wpm, best_accuracy, achieved_at) values (?, ?, ?, ?, now())
				on conflict (user_id, layout) do update
				  set best_wpm = excluded.best_wpm, best_accuracy = excluded.best_accuracy, achieved_at = excluded.achieved_at
				  where personal_bests.best_wpm < excluded.best_wpm""")
			.params(uid, r.layout(), score, acc)
			.update();

		int streak = streakEndingOn(uid, today);
		db.sql("""
				insert into user_stats (user_id, current_streak, longest_streak, last_practice_date, updated_at)
				values (?, ?, ?, ?, now())
				on conflict (user_id) do update
				  set current_streak = excluded.current_streak,
				      longest_streak = greatest(user_stats.longest_streak, excluded.current_streak),
				      last_practice_date = excluded.last_practice_date,
				      updated_at = excluded.updated_at""")
			.params(uid, streak, streak, today)
			.update();
		return score;
	}

	/** Consecutive UTC days, ending on {@code day}, with at least one finished test. */
	private int streakEndingOn(UUID uid, LocalDate day) {
		List<LocalDate> dates = db.sql("""
				select distinct test_date from daily_test_scores
				where user_id = ? and test_date <= ? order by test_date desc limit 3660""")
			.params(uid, day)
			.query(LocalDate.class)
			.list();
		int streak = 0;
		for (LocalDate d : dates) {
			if (!d.equals(day.minusDays(streak))) break;
			streak++;
		}
		return streak;
	}

	private void requireProfile(UUID uid) {
		boolean has = db.sql("select exists (select 1 from profiles where id = ?)").param(uid).query(Boolean.class).single();
		if (!has) throw new ResponseStatusException(HttpStatus.FORBIDDEN, "Pick a username first");
	}

	private static ResponseStatusException bad(String reason) {
		return new ResponseStatusException(HttpStatus.BAD_REQUEST, reason);
	}

}
