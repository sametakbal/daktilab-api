package com.daktilab.api.auth;

import java.util.Locale;
import java.util.UUID;

import org.springframework.dao.DuplicateKeyException;
import org.springframework.http.HttpStatus;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.security.crypto.password.PasswordEncoder;
import org.springframework.stereotype.Service;
import org.springframework.transaction.annotation.Transactional;
import org.springframework.web.server.ResponseStatusException;

@Service
public class UserService {

	private final JdbcClient db;

	private final PasswordEncoder passwords;

	/** Compared against when the email is unknown, so both failures take the same time. */
	private final String dummyHash;

	public UserService(JdbcClient db, PasswordEncoder passwords) {
		this.db = db;
		this.passwords = passwords;
		this.dummyHash = passwords.encode("not-a-real-password");
	}

	public UUID signUp(String email, String password) {
		try {
			return db.sql("insert into users (email, password_hash) values (?, ?) returning id")
				.params(normalize(email), passwords.encode(password))
				.query(UUID.class)
				.single();
		}
		catch (DuplicateKeyException e) {
			throw new ResponseStatusException(HttpStatus.CONFLICT, "User already registered");
		}
	}

	public UUID signIn(String email, String password) {
		record Row(UUID id, String passwordHash) {
		}
		Row row = db.sql("select id, password_hash from users where email = ?")
			.param(normalize(email))
			.query(Row.class)
			.optional()
			.orElse(null);
		boolean ok = passwords.matches(password, row != null && row.passwordHash() != null ? row.passwordHash() : dummyHash);
		if (row == null || !ok) throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "Invalid login credentials");
		return row.id();
	}

	/** The account behind a Google/GitHub identity, created on its first login. */
	@Transactional
	public UUID findOrCreateIdentity(String provider, String subject, String email) {
		var existing = db.sql("select user_id from user_identities where provider = ? and subject = ?")
			.params(provider, subject)
			.query(UUID.class)
			.optional();
		if (existing.isPresent()) return existing.get();
		UUID userId = db.sql("insert into users default values returning id").query(UUID.class).single();
		db.sql("insert into user_identities (provider, subject, user_id, email) values (?, ?, ?, ?)")
			.params(provider, subject, userId, email)
			.update();
		return userId;
	}

	private static String normalize(String email) {
		return email.strip().toLowerCase(Locale.ROOT);
	}

}
