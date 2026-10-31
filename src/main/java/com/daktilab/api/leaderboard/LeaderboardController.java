package com.daktilab.api.leaderboard;

import java.util.List;

import jakarta.validation.constraints.Max;
import jakarta.validation.constraints.Min;
import jakarta.validation.constraints.Pattern;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RequestParam;
import org.springframework.web.bind.annotation.RestController;

@RestController
@RequestMapping("/api/leaderboard")
public class LeaderboardController {

	public record Entry(String username, double value) {
	}

	private final JdbcClient db;

	public LeaderboardController(JdbcClient db) {
		this.db = db;
	}

	/** Best ranked-test score per player for one keyboard layout. */
	@GetMapping("/wpm")
	public List<Entry> wpm(@RequestParam @Pattern(regexp = "tr-q|tr-f|en-us") String layout,
			@RequestParam(defaultValue = "50") @Min(1) @Max(100) int limit) {
		return db.sql("""
				select p.username, b.best_wpm as value
				from personal_bests b join profiles p on p.id = b.user_id
				where b.layout = ? order by b.best_wpm desc, b.achieved_at limit ?""")
			.params(layout, limit)
			.query(Entry.class)
			.list();
	}

	/** Longest run of consecutive days with a finished ranked test. */
	@GetMapping("/streak")
	public List<Entry> streak(@RequestParam(defaultValue = "50") @Min(1) @Max(100) int limit) {
		return db.sql("""
				select p.username, s.longest_streak as value
				from user_stats s join profiles p on p.id = s.user_id
				order by s.longest_streak desc, s.updated_at limit ?""")
			.param(limit)
			.query(Entry.class)
			.list();
	}

}
