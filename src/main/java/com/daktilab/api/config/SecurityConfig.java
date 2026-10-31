package com.daktilab.api.config;

import java.nio.charset.StandardCharsets;
import java.security.SecureRandom;
import java.util.List;

import javax.crypto.SecretKey;
import javax.crypto.spec.SecretKeySpec;

import com.daktilab.api.auth.OAuthLoginHandler;
import com.nimbusds.jose.jwk.source.ImmutableSecret;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.boot.autoconfigure.condition.ConditionalOnWebApplication;
import org.springframework.context.annotation.Bean;
import org.springframework.context.annotation.Configuration;
import org.springframework.http.HttpStatus;
import org.springframework.security.config.Customizer;
import org.springframework.security.config.annotation.web.builders.HttpSecurity;
import org.springframework.security.config.http.SessionCreationPolicy;
import org.springframework.security.config.oauth2.client.CommonOAuth2Provider;
import org.springframework.security.crypto.factory.PasswordEncoderFactories;
import org.springframework.security.crypto.password.PasswordEncoder;
import org.springframework.security.oauth2.client.registration.ClientRegistration;
import org.springframework.security.oauth2.client.registration.InMemoryClientRegistrationRepository;
import org.springframework.security.oauth2.jose.jws.MacAlgorithm;
import org.springframework.security.oauth2.jwt.JwtDecoder;
import org.springframework.security.oauth2.jwt.JwtEncoder;
import org.springframework.security.oauth2.jwt.NimbusJwtDecoder;
import org.springframework.security.oauth2.jwt.NimbusJwtEncoder;
import org.springframework.security.web.SecurityFilterChain;
import org.springframework.security.web.authentication.HttpStatusEntryPoint;
import org.springframework.security.web.context.RequestAttributeSecurityContextRepository;
import org.springframework.security.web.savedrequest.NullRequestCache;
import org.springframework.web.cors.CorsConfiguration;
import org.springframework.web.cors.CorsConfigurationSource;
import org.springframework.web.cors.UrlBasedCorsConfigurationSource;

@Configuration(proxyBeanMethods = false)
@ConditionalOnWebApplication
public class SecurityConfig {

	private static final Logger log = LoggerFactory.getLogger(SecurityConfig.class);

	private static final String[] PUBLIC = { "/api/auth/**", "/api/words/**", "/api/leaderboard/**", "/actuator/health",
			"/oauth2/**", "/login/oauth2/**", "/error" };

	@Bean
	SecurityFilterChain securityFilterChain(HttpSecurity http, AppProperties props, OAuthLoginHandler oauthHandler) throws Exception {
		http
			// The API is authenticated by bearer tokens only; nothing reads a cookie, so CSRF doesn't apply.
			.csrf(csrf -> csrf.disable())
			.cors(Customizer.withDefaults())
			// A session exists only during an OAuth login (to hold its state) and is never used to authenticate.
			.sessionManagement(s -> s.sessionCreationPolicy(SessionCreationPolicy.IF_REQUIRED))
			.securityContext(c -> c.securityContextRepository(new RequestAttributeSecurityContextRepository()))
			.requestCache(c -> c.requestCache(new NullRequestCache()))
			.authorizeHttpRequests(a -> a.requestMatchers(PUBLIC).permitAll().anyRequest().authenticated())
			.oauth2ResourceServer(o -> o.jwt(Customizer.withDefaults()))
			.exceptionHandling(e -> e.authenticationEntryPoint(new HttpStatusEntryPoint(HttpStatus.UNAUTHORIZED)));

		List<ClientRegistration> registrations = clientRegistrations(props);
		if (!registrations.isEmpty()) {
			http.oauth2Login(o -> o.clientRegistrationRepository(new InMemoryClientRegistrationRepository(registrations))
				.successHandler(oauthHandler)
				.failureHandler(oauthHandler));
		}
		return http.build();
	}

	private static List<ClientRegistration> clientRegistrations(AppProperties props) {
		return props.oauth().configured().entrySet().stream().map(e -> {
			CommonOAuth2Provider provider = e.getKey().equals("google") ? CommonOAuth2Provider.GOOGLE : CommonOAuth2Provider.GITHUB;
			ClientRegistration.Builder b = provider.getBuilder(e.getKey())
				.clientId(e.getValue().clientId())
				.clientSecret(e.getValue().clientSecret());
			// Only an id is needed; GitHub's default "read:user" scope already returns it.
			if (e.getKey().equals("google")) b.scope("openid", "email");
			return b.build();
		}).toList();
	}

	@Bean
	CorsConfigurationSource corsConfigurationSource(AppProperties props) {
		CorsConfiguration cors = new CorsConfiguration();
		cors.setAllowedOrigins(List.of(props.frontendOrigin()));
		cors.setAllowedMethods(List.of("GET", "POST", "PUT", "DELETE"));
		cors.setAllowedHeaders(List.of("Authorization", "Content-Type"));
		cors.setMaxAge(3600L);
		UrlBasedCorsConfigurationSource source = new UrlBasedCorsConfigurationSource();
		source.registerCorsConfiguration("/api/**", cors);
		return source;
	}

	@Bean
	SecretKey jwtKey(AppProperties props) {
		String secret = props.jwt().secret();
		byte[] bytes;
		if (secret == null || secret.isBlank()) {
			log.warn("JWT_SECRET is not set; using a random key, so everyone is signed out when the server restarts");
			bytes = new byte[32];
			new SecureRandom().nextBytes(bytes);
		}
		else {
			bytes = secret.getBytes(StandardCharsets.UTF_8);
			if (bytes.length < 32) throw new IllegalStateException("JWT_SECRET must be at least 32 characters");
		}
		return new SecretKeySpec(bytes, "HmacSHA256");
	}

	@Bean
	JwtEncoder jwtEncoder(SecretKey jwtKey) {
		return new NimbusJwtEncoder(new ImmutableSecret<>(jwtKey));
	}

	@Bean
	JwtDecoder jwtDecoder(SecretKey jwtKey) {
		return NimbusJwtDecoder.withSecretKey(jwtKey).macAlgorithm(MacAlgorithm.HS256).build();
	}

	@Bean
	PasswordEncoder passwordEncoder() {
		return PasswordEncoderFactories.createDelegatingPasswordEncoder();
	}

}
