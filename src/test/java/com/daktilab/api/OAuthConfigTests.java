package com.daktilab.api;

import static org.hamcrest.Matchers.startsWith;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.get;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.header;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.jsonPath;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.redirectedUrl;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.status;

import org.junit.jupiter.api.Test;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.boot.test.context.SpringBootTest;
import org.springframework.boot.webmvc.test.autoconfigure.AutoConfigureMockMvc;
import org.springframework.context.annotation.Import;
import org.springframework.test.web.servlet.MockMvc;

@Import(TestcontainersConfiguration.class)
@SpringBootTest(properties = { "app.oauth.google.client-id=gid", "app.oauth.google.client-secret=gsecret",
		"app.oauth.github.client-id=hid", "app.oauth.github.client-secret=hsecret" })
@AutoConfigureMockMvc
class OAuthConfigTests {

	@Autowired
	MockMvc mvc;

	@Test
	void configuredProvidersAreListedAndRedirectToTheirLoginPage() throws Exception {
		mvc.perform(get("/api/auth/providers")).andExpect(jsonPath("$.providers[0]").value("google"))
			.andExpect(jsonPath("$.providers[1]").value("github"));
		mvc.perform(get("/oauth2/authorization/google"))
			.andExpect(status().is3xxRedirection())
			.andExpect(header().string("Location", startsWith("https://accounts.google.com/o/oauth2/v2/auth")));
		mvc.perform(get("/oauth2/authorization/github"))
			.andExpect(status().is3xxRedirection())
			.andExpect(header().string("Location", startsWith("https://github.com/login/oauth/authorize")));
	}

	@Test
	void failedLoginsReturnToTheFrontend() throws Exception {
		mvc.perform(get("/login/oauth2/code/google").param("code", "x").param("state", "unknown"))
			.andExpect(redirectedUrl("http://localhost:5173/#/login?oauth_error=1"));
	}

}
