package com.daktilab.api.config;

import java.net.URI;
import java.time.Duration;
import java.util.LinkedHashMap;
import java.util.Map;

import org.springframework.boot.context.properties.ConfigurationProperties;

@ConfigurationProperties("app")
public record AppProperties(String frontendUrl, Jwt jwt, OAuth oauth) {

	public record Jwt(String secret, Duration accessTtl, Duration refreshTtl) {
	}

	public record OAuth(Client google, Client github) {

		/** Providers with both a client id and secret, keyed by registration id ("google", "github"). */
		public Map<String, Client> configured() {
			Map<String, Client> out = new LinkedHashMap<>();
			if (google != null && google.isSet()) out.put("google", google);
			if (github != null && github.isSet()) out.put("github", github);
			return out;
		}
	}

	public record Client(String clientId, String clientSecret) {

		boolean isSet() {
			return clientId != null && !clientId.isBlank() && clientSecret != null && !clientSecret.isBlank();
		}
	}

	/** Scheme, host and port of {@link #frontendUrl()}, for CORS. */
	public String frontendOrigin() {
		URI uri = URI.create(frontendUrl);
		return uri.getScheme() + "://" + uri.getAuthority();
	}

	/** A frontend route; the app uses a hash router, so routes live after "#". */
	public String frontendRoute(String route) {
		return frontendUrl.replaceAll("/+$", "") + "/#" + route;
	}

}
