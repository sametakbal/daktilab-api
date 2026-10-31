package com.daktilab.api.words;

import java.io.BufferedReader;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.sql.Connection;
import java.sql.PreparedStatement;
import java.sql.SQLException;
import java.text.Normalizer;
import java.util.LinkedHashSet;
import java.util.Locale;
import java.util.Map;
import java.util.Set;
import java.util.regex.Pattern;

import javax.sql.DataSource;

import com.daktilab.api.DaktilabApiApplication;
import org.postgresql.copy.CopyIn;
import org.postgresql.copy.CopyManager;
import org.postgresql.core.BaseConnection;
import org.springframework.boot.WebApplicationType;
import org.springframework.boot.builder.SpringApplicationBuilder;
import org.springframework.context.ConfigurableApplicationContext;

/**
 * Replaces one language's dictionary with a one-word-per-line file:
 *
 * <pre>java -Xmx4g -jar daktilab-api.jar import-words &lt;tr|en&gt; &lt;file&gt;</pre>
 *
 * Lowercases each line, keeps 2–20 letter words made of that language's letters and drops duplicates.
 * Runs in one transaction, so the old dictionary stays in place if anything fails.
 */
public final class WordImporter {

	private static final Map<String, Pattern> LETTERS = Map.of("tr", Pattern.compile("[a-zçğıöşü]+"), "en", Pattern.compile("[a-z]+"));

	private static final int MIN_LEN = 2;

	private static final int MAX_LEN = 20;

	private WordImporter() {
	}

	public static int run(String[] args) {
		if (args.length < 2 || !LETTERS.containsKey(args[0])) {
			System.err.println("usage: import-words <tr|en> <file>");
			return 1;
		}
		String lang = args[0];
		Path file = Path.of(args[1]);
		try (ConfigurableApplicationContext ctx = new SpringApplicationBuilder(DaktilabApiApplication.class)
			.web(WebApplicationType.NONE)
			.run()) {
			long t0 = System.nanoTime();
			Set<String> words = read(lang, file);
			System.out.printf("%s: %,d unique words after cleaning%n", lang, words.size());
			write(ctx.getBean(DataSource.class), lang, words);
			System.out.printf("%s: done in %ds%n", lang, (System.nanoTime() - t0) / 1_000_000_000);
			return 0;
		}
		catch (IOException | SQLException e) {
			System.err.println("import failed: " + e.getMessage());
			return 1;
		}
	}

	static Set<String> read(String lang, Path file) throws IOException {
		Pattern letters = LETTERS.get(lang);
		Locale locale = Locale.forLanguageTag(lang);
		Set<String> seen = new LinkedHashSet<>();
		try (BufferedReader in = Files.newBufferedReader(file, StandardCharsets.UTF_8)) {
			for (String line; (line = in.readLine()) != null;) {
				String w = Normalizer.normalize(line.strip(), Normalizer.Form.NFC).toLowerCase(locale);
				int len = w.codePointCount(0, w.length());
				if (len >= MIN_LEN && len <= MAX_LEN && letters.matcher(w).matches()) seen.add(w);
			}
		}
		return seen;
	}

	private static void write(DataSource dataSource, String lang, Set<String> words) throws SQLException {
		try (Connection conn = dataSource.getConnection()) {
			conn.setAutoCommit(false);
			try (PreparedStatement del = conn.prepareStatement("delete from words where lang = ?")) {
				del.setString(1, lang);
				del.executeUpdate();
			}
			// COPY is far faster than inserts for millions of rows. Words are letters only, so no escaping is needed.
			CopyIn copy = new CopyManager(conn.unwrap(BaseConnection.class)).copyIn("copy words (lang, n, word) from stdin");
			StringBuilder buf = new StringBuilder(1 << 16);
			int n = 0;
			int reported = 0;
			for (String w : words) {
				buf.append(lang).append('\t').append(++n).append('\t').append(w).append('\n');
				if (buf.length() > 60_000 || n == words.size()) {
					byte[] bytes = buf.toString().getBytes(StandardCharsets.UTF_8);
					copy.writeToCopy(bytes, 0, bytes.length);
					buf.setLength(0);
					if (n - reported >= 250_000 || n == words.size()) {
						reported = n;
						System.out.printf("\r%s: %,d / %,d", lang, n, words.size());
					}
				}
			}
			copy.endCopy();
			conn.commit();
			System.out.println();
		}
	}

}
