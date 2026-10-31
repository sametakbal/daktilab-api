package com.daktilab.api.auth;

import java.io.IOException;
import java.net.URLEncoder;
import java.nio.charset.StandardCharsets;
import java.util.UUID;

import com.daktilab.api.config.AppProperties;
import jakarta.servlet.http.HttpServletRequest;
import jakarta.servlet.http.HttpServletResponse;
import jakarta.servlet.http.HttpSession;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.security.core.Authentication;
import org.springframework.security.core.AuthenticationException;
import org.springframework.security.oauth2.client.authentication.OAuth2AuthenticationToken;
import org.springframework.security.web.authentication.AuthenticationFailureHandler;
import org.springframework.security.web.authentication.AuthenticationSuccessHandler;
import org.springframework.stereotype.Component;

/**
 * Ends a Google/GitHub login by sending the browser back to the frontend with a one-time code
 * (never the tokens themselves, which would linger in browser history and server logs).
 */
@Component
public class OAuthLoginHandler implements AuthenticationSuccessHandler, AuthenticationFailureHandler {

	private static final Logger log = LoggerFactory.getLogger(OAuthLoginHandler.class);

	private final UserService users;

	private final TokenService tokens;

	private final AppProperties props;

	public OAuthLoginHandler(UserService users, TokenService tokens, AppProperties props) {
		this.users = users;
		this.tokens = tokens;
		this.props = props;
	}

	@Override
	public void onAuthenticationSuccess(HttpServletRequest request, HttpServletResponse response, Authentication authentication)
			throws IOException {
		OAuth2AuthenticationToken token = (OAuth2AuthenticationToken) authentication;
		Object email = token.getPrincipal().getAttributes().get("email");
		// getName() is the provider's stable user id: Google's "sub", GitHub's numeric "id".
		UUID userId = users.findOrCreateIdentity(token.getAuthorizedClientRegistrationId(), token.getName(),
				email instanceof String s ? s : null);
		String code = tokens.issueAuthCode(userId);
		endSession(request);
		response.sendRedirect(props.frontendRoute("/login?oauth_code=" + URLEncoder.encode(code, StandardCharsets.UTF_8)));
	}

	@Override
	public void onAuthenticationFailure(HttpServletRequest request, HttpServletResponse response, AuthenticationException exception)
			throws IOException {
		log.info("OAuth login failed: {}", exception.getMessage());
		endSession(request);
		response.sendRedirect(props.frontendRoute("/login?oauth_error=1"));
	}

	private static void endSession(HttpServletRequest request) {
		HttpSession session = request.getSession(false);
		if (session != null) session.invalidate();
	}

}
