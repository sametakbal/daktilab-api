package com.daktilab.api.progress;

import java.util.UUID;

import org.springframework.dao.DataAccessException;
import org.springframework.http.HttpStatus;
import org.springframework.http.MediaType;
import org.springframework.http.ResponseEntity;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.security.core.annotation.AuthenticationPrincipal;
import org.springframework.security.oauth2.jwt.Jwt;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.PutMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.ResponseStatus;
import org.springframework.web.bind.annotation.RestController;
import org.springframework.web.server.ResponseStatusException;

/**
 * Cloud copy of the browser's progress snapshot. The client merges it with its local copy,
 * so the server only stores the JSON as-is (Postgres checks that it's an object).
 */
@RestController
@RequestMapping("/api/progress")
public class ProgressController {

	private static final int MAX_CHARS = 2_000_000;

	private final JdbcClient db;

	public ProgressController(JdbcClient db) {
		this.db = db;
	}

	@GetMapping(produces = MediaType.APPLICATION_JSON_VALUE)
	public ResponseEntity<String> get(@AuthenticationPrincipal Jwt jwt) {
		return db.sql("select data::text from progress_sync where user_id = ?")
			.param(UUID.fromString(jwt.getSubject()))
			.query(String.class)
			.optional()
			.map(ResponseEntity::ok)
			.orElseGet(() -> ResponseEntity.noContent().build());
	}

	@PutMapping(consumes = MediaType.APPLICATION_JSON_VALUE)
	@ResponseStatus(HttpStatus.NO_CONTENT)
	public void put(@AuthenticationPrincipal Jwt jwt, @RequestBody String body) {
		if (body.length() > MAX_CHARS) throw new ResponseStatusException(HttpStatus.CONTENT_TOO_LARGE, "Progress is too large");
		try {
			db.sql("""
					insert into progress_sync (user_id, data, updated_at) values (?, ?::jsonb, now())
					on conflict (user_id) do update set data = excluded.data, updated_at = excluded.updated_at""")
				.params(UUID.fromString(jwt.getSubject()), body)
				.update();
		}
		catch (DataAccessException e) {
			throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "Progress must be a JSON object");
		}
	}

}
