package com.daktilab.api.auth;

import java.util.List;
import java.util.Map;

import com.daktilab.api.auth.TokenService.Tokens;
import com.daktilab.api.config.AppProperties;
import jakarta.validation.Valid;
import jakarta.validation.constraints.Email;
import jakarta.validation.constraints.NotBlank;
import jakarta.validation.constraints.Size;
import org.springframework.http.HttpStatus;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.ResponseStatus;
import org.springframework.web.bind.annotation.RestController;

@RestController
@RequestMapping("/api/auth")
public class AuthController {

	public record Credentials(@NotBlank @Email @Size(max = 254) String email, @NotBlank @Size(min = 8, max = 72) String password) {
	}

	public record RefreshRequest(@NotBlank String refreshToken) {
	}

	public record CodeRequest(@NotBlank String code) {
	}

	private final UserService users;

	private final TokenService tokens;

	private final List<String> providers;

	public AuthController(UserService users, TokenService tokens, AppProperties props) {
		this.users = users;
		this.tokens = tokens;
		this.providers = List.copyOf(props.oauth().configured().keySet());
	}

	/** OAuth providers the server has credentials for; log in at {@code /oauth2/authorization/{id}}. */
	@GetMapping("/providers")
	public Map<String, List<String>> providers() {
		return Map.of("providers", providers);
	}

	@PostMapping("/signup")
	public Tokens signUp(@Valid @RequestBody Credentials body) {
		return tokens.issue(users.signUp(body.email(), body.password()));
	}

	@PostMapping("/signin")
	public Tokens signIn(@Valid @RequestBody Credentials body) {
		return tokens.issue(users.signIn(body.email(), body.password()));
	}

	@PostMapping("/refresh")
	public Tokens refresh(@Valid @RequestBody RefreshRequest body) {
		return tokens.refresh(body.refreshToken());
	}

	@PostMapping("/signout")
	@ResponseStatus(HttpStatus.NO_CONTENT)
	public void signOut(@Valid @RequestBody RefreshRequest body) {
		tokens.revoke(body.refreshToken());
	}

	/** Trades the one-time code from an OAuth redirect for tokens. */
	@PostMapping("/exchange")
	public Tokens exchange(@Valid @RequestBody CodeRequest body) {
		return tokens.exchangeAuthCode(body.code());
	}

}
