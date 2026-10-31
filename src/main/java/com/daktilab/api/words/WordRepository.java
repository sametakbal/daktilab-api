package com.daktilab.api.words;

import java.util.List;

import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.stereotype.Repository;

@Repository
public class WordRepository {

	public static final int MAX_COUNT = 1000;

	private final JdbcClient db;

	public WordRepository(JdbcClient db) {
		this.db = db;
	}

	/** Random sample (with possible repeats): draws random n values, then joins on the primary key. */
	public List<String> random(String lang, int count) {
		return db.sql("""
				with bounds as (
				  select max(n) as mx from words where lang = :lang
				),
				picks as materialized (
				  select 1 + floor(random() * b.mx)::int as n
				  from bounds b, generate_series(1, :count)
				  where b.mx is not null
				)
				select w.word from picks p join words w on w.lang = :lang and w.n = p.n""")
			.param("lang", lang)
			.param("count", Math.clamp(count, 0, MAX_COUNT))
			.query(String.class)
			.list();
	}

}
