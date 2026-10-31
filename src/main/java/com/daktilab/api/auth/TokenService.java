package com.daktilab.api.auth;

import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.security.SecureRandom;
import java.sql.Timestamp;
import java.time.Duration;
import java.time.Instant;
import java.util.Base64;
import java.util.HexFormat;
import java.util.Optional;
import java.util.UUID;

import com.daktilab.api.config.AppProperties;
import org.springframework.http.HttpStatus;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.security.oauth2.jose.jws.MacAlgorithm;
import org.springframework.security.oauth2.jwt.JwsHeader;
import org.springframework.security.oauth2.jwt.JwtClaimsSet;
import org.springframework.security.oauth2.jwt.JwtEncoder;
import org.springframework.security.oauth2.jwt.JwtEncoderParameters;
import org.springframework.stereotype.Service;
import org.springframework.web.server.ResponseStatusException;

/**
 * Short-lived JWT access tokens plus opaque, single-use refresh tokens and OAuth hand-off codes.
 * Only SHA-256 hashes of the opaque values are stored.
 */
@Service
public class TokenService {

	private static final SecureRandom RANDOM = new SecureRandom();

	/** How long the frontend has to exchange an OAuth hand-off code for tokens. */
	private static final Duration AUTH_CODE_TTL = Duration.ofMinutes(1);

	public record Tokens(String accessToken, String refreshToken, long expiresIn) {
	}

	private final JwtEncoder encoder;

	private final JdbcClient db;

	private final AppProperties.Jwt jwt;

	public TokenService(JwtEncoder encoder, JdbcClient db, AppProperties props) {
		this.encoder = encoder;
		this.db = db;
		this.jwt = props.jwt();
	}

	public Tokens issue(UUID userId) {
		Instant now = Instant.now();
		JwtClaimsSet claims = JwtClaimsSet.builder()
			.issuer("daktilab")
			.subject(userId.toString())
			.issuedAt(now)
			.expiresAt(now.plus(jwt.accessTtl()))
			.build();
		String access = encoder.encode(JwtEncoderParameters.from(JwsHeader.with(MacAlgorithm.HS256).build(), claims))
			.getTokenValue();

		String refresh = randomToken();
		db.sql("delete from refresh_tokens where user_id = ? and expires_at < now()").param(userId).update();
		db.sql("insert into refresh_tokens (token_hash, user_id, expires_at) values (?, ?, ?)")
			.params(hash(refresh), userId, Timestamp.from(now.plus(jwt.refreshTtl())))
			.update();
		return new Tokens(access, refresh, jwt.accessTtl().toSeconds());
	}

	/** Rotates a refresh token: the old one stops working and a fresh pair is returned. */
	public Tokens refresh(String refreshToken) {
		UUID userId = consume("refresh_tokens", "token_hash", refreshToken)
			.orElseThrow(() -> new ResponseStatusException(HttpStatus.UNAUTHORIZED, "Session expired, sign in again"));
		return issue(userId);
	}

	public void revoke(String refreshToken) {
		db.sql("delete from refresh_tokens where token_hash = ?").param(hash(refreshToken)).update();
	}

	public String issueAuthCode(UUID userId) {
		String code = randomToken();
		db.sql("delete from auth_codes where expires_at < now()").update();
		db.sql("insert into auth_codes (code_hash, user_id, expires_at) values (?, ?, ?)")
			.params(hash(code), userId, Timestamp.from(Instant.now().plus(AUTH_CODE_TTL)))
			.update();
		return code;
	}

	public Tokens exchangeAuthCode(String code) {
		UUID userId = consume("auth_codes", "code_hash", code)
			.orElseThrow(() -> new ResponseStatusException(HttpStatus.BAD_REQUEST, "Sign-in link expired, try again"));
		return issue(userId);
	}

	/** Deletes the row for an unexpired token and returns its user, so each token works once. */
	private Optional<UUID> consume(String table, String column, String token) {
		return db.sql("delete from " + table + " where " + column + " = ? and expires_at > now() returning user_id")
			.param(hash(token))
			.query(UUID.class)
			.optional();
	}

	private static String randomToken() {
		byte[] bytes = new byte[32];
		RANDOM.nextBytes(bytes);
		return Base64.getUrlEncoder().withoutPadding().encodeToString(bytes);
	}

	private static String hash(String token) {
		try {
			return HexFormat.of().formatHex(MessageDigest.getInstance("SHA-256").digest(token.getBytes(StandardCharsets.UTF_8)));
		}
		catch (NoSuchAlgorithmException e) {
			throw new IllegalStateException(e);
		}
	}

}
