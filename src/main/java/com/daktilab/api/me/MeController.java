package com.daktilab.api.me;

import java.util.UUID;

import jakarta.validation.Valid;
import jakarta.validation.constraints.NotNull;
import jakarta.validation.constraints.Pattern;
import org.springframework.dao.DuplicateKeyException;
import org.springframework.http.HttpStatus;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.security.core.annotation.AuthenticationPrincipal;
import org.springframework.security.oauth2.jwt.Jwt;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.PutMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RestController;
import org.springframework.web.server.ResponseStatusException;

/** The signed-in account and its public username (needed before ranked tests and the leaderboard). */
@RestController
@RequestMapping("/api/me")
public class MeController {

	public record Profile(UUID id, String username) {
	}

	public record Me(UUID id, String email, Profile profile) {
	}

	public record UsernameRequest(
			@NotNull @Pattern(regexp = "[\\p{L}\\p{N}_.-]{3,24}", message = "3-24 letters, digits, '.', '_' or '-'") String username) {
	}

	private final JdbcClient db;

	public MeController(JdbcClient db) {
		this.db = db;
	}

	@GetMapping
	public Me me(@AuthenticationPrincipal Jwt jwt) {
		UUID uid = UUID.fromString(jwt.getSubject());
		String email = db.sql("""
				select coalesce(u.email, (select i.email from user_identities i where i.user_id = u.id limit 1))
				from users u where u.id = ?""")
			.param(uid)
			.query(String.class)
			.optional()
			.orElseThrow(() -> new ResponseStatusException(HttpStatus.UNAUTHORIZED, "Account no longer exists"));
		return new Me(uid, email, profile(uid));
	}

	/** Claims a username on first login, or renames it later. */
	@PutMapping("/username")
	public Profile setUsername(@AuthenticationPrincipal Jwt jwt, @Valid @RequestBody UsernameRequest body) {
		UUID uid = UUID.fromString(jwt.getSubject());
		try {
			db.sql("insert into profiles (id, username) values (?, ?) on conflict (id) do update set username = excluded.username")
				.params(uid, body.username())
				.update();
		}
		catch (DuplicateKeyException e) {
			throw new ResponseStatusException(HttpStatus.CONFLICT, "Username is taken");
		}
		return profile(uid);
	}

	private Profile profile(UUID uid) {
		return db.sql("select id, username from profiles where id = ?").param(uid).query(Profile.class).optional().orElse(null);
	}

}
