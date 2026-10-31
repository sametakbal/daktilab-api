package com.daktilab.api;

import static org.assertj.core.api.Assertions.assertThat;
import static org.hamcrest.Matchers.containsString;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.get;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.post;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.put;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.content;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.jsonPath;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.status;

import java.util.Arrays;
import java.util.UUID;
import java.util.stream.Collectors;

import com.jayway.jsonpath.JsonPath;
import org.junit.jupiter.api.Test;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.boot.test.context.SpringBootTest;
import org.springframework.boot.webmvc.test.autoconfigure.AutoConfigureMockMvc;
import org.springframework.context.annotation.Import;
import org.springframework.http.MediaType;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.test.web.servlet.MockMvc;
import org.springframework.test.web.servlet.request.MockHttpServletRequestBuilder;

@Import(TestcontainersConfiguration.class)
@SpringBootTest
@AutoConfigureMockMvc
class ApiFlowTests {

	@Autowired
	MockMvc mvc;

	@Autowired
	JdbcClient db;

	private static MockHttpServletRequestBuilder json(MockHttpServletRequestBuilder req, String body) {
		return req.contentType(MediaType.APPLICATION_JSON).content(body);
	}

	private static MockHttpServletRequestBuilder auth(MockHttpServletRequestBuilder req, String token) {
		return req.header("Authorization", "Bearer " + token);
	}

	private String signUp(String email) throws Exception {
		String body = mvc.perform(json(post("/api/auth/signup"), "{\"email\":\"" + email + "\",\"password\":\"hunter2hunter2\"}"))
			.andExpect(status().isOk())
			.andReturn()
			.getResponse()
			.getContentAsString();
		return JsonPath.read(body, "$.accessToken");
	}

	@Test
	void emailAccountsSignInAndRotateRefreshTokens() throws Exception {
		signUp("ada@example.com");
		mvc.perform(json(post("/api/auth/signup"), "{\"email\":\"Ada@example.com\",\"password\":\"hunter2hunter2\"}"))
			.andExpect(status().isConflict());
		mvc.perform(json(post("/api/auth/signup"), "{\"email\":\"bob@example.com\",\"password\":\"short\"}"))
			.andExpect(status().isBadRequest())
			.andExpect(jsonPath("$.detail", containsString("password")));
		mvc.perform(json(post("/api/auth/signin"), "{\"email\":\"ada@example.com\",\"password\":\"wrong-password\"}"))
			.andExpect(status().isBadRequest())
			.andExpect(jsonPath("$.detail").value("Invalid login credentials"));

		String body = mvc.perform(json(post("/api/auth/signin"), "{\"email\":\"ada@example.com\",\"password\":\"hunter2hunter2\"}"))
			.andExpect(status().isOk())
			.andReturn()
			.getResponse()
			.getContentAsString();
		String refresh = JsonPath.read(body, "$.refreshToken");
		mvc.perform(json(post("/api/auth/refresh"), "{\"refreshToken\":\"" + refresh + "\"}")).andExpect(status().isOk());
		mvc.perform(json(post("/api/auth/refresh"), "{\"refreshToken\":\"" + refresh + "\"}")).andExpect(status().isUnauthorized());
	}

	@Test
	void protectedEndpointsNeedAToken() throws Exception {
		mvc.perform(get("/api/me")).andExpect(status().isUnauthorized());
		mvc.perform(auth(get("/api/me"), "not-a-jwt")).andExpect(status().isUnauthorized());
		mvc.perform(get("/api/auth/providers")).andExpect(status().isOk()).andExpect(jsonPath("$.providers").isEmpty());
	}

	@Test
	void usernamesAreUniqueIgnoringCase() throws Exception {
		String a = signUp("cem@example.com");
		String b = signUp("deniz@example.com");
		mvc.perform(auth(get("/api/me"), a)).andExpect(jsonPath("$.email").value("cem@example.com")).andExpect(jsonPath("$.profile").isEmpty());
		mvc.perform(json(auth(put("/api/me/username"), a), "{\"username\":\"Cem_1\"}"))
			.andExpect(status().isOk())
			.andExpect(jsonPath("$.username").value("Cem_1"));
		mvc.perform(json(auth(put("/api/me/username"), b), "{\"username\":\"cem_1\"}")).andExpect(status().isConflict());
		mvc.perform(json(auth(put("/api/me/username"), b), "{\"username\":\"x\"}")).andExpect(status().isBadRequest());
	}

	@Test
	void progressRoundTrips() throws Exception {
		String t = signUp("elif@example.com");
		mvc.perform(auth(get("/api/progress"), t)).andExpect(status().isNoContent());
		mvc.perform(json(auth(put("/api/progress"), t), "{\"layouts\":{},\"history\":[]}")).andExpect(status().isNoContent());
		mvc.perform(auth(get("/api/progress"), t)).andExpect(status().isOk()).andExpect(content().json("{\"layouts\":{},\"history\":[]}"));
		mvc.perform(json(auth(put("/api/progress"), t), "[1, 2]")).andExpect(status().isBadRequest());
	}

	@Test
	void rankedTestIsScoredOnTheServer() throws Exception {
		String t = signUp("fatih@example.com");
		String start = "{\"lang\":\"en\",\"layout\":\"en-us\"}";
		mvc.perform(json(auth(post("/api/tests"), t), start)).andExpect(status().isForbidden());
		mvc.perform(json(auth(put("/api/me/username"), t), "{\"username\":\"fatih\"}")).andExpect(status().isOk());

		String run = mvc.perform(json(auth(post("/api/tests"), t), start))
			.andExpect(status().isOk())
			.andReturn()
			.getResponse()
			.getContentAsString();
		String id = JsonPath.read(run, "$.id");
		String text = JsonPath.read(run, "$.text");
		assertThat(text).hasSizeGreaterThanOrEqualTo(2500).matches("[a-z ]+");

		String typed = Arrays.stream(text.split(" ")).limit(3).collect(Collectors.joining(" ")) + " ";
		String finish = "{\"typed\":\"" + typed + "\",\"accuracy\":98.5}";
		mvc.perform(json(auth(post("/api/tests/" + id + "/finish"), t), finish))
			.andExpect(status().isBadRequest())
			.andExpect(jsonPath("$.detail").value("Test finished too early"));

		db.sql("update test_runs set started_at = now() - interval '61 seconds' where id = ?").param(UUID.fromString(id)).update();
		mvc.perform(json(auth(post("/api/tests/" + id + "/finish"), t), finish))
			.andExpect(status().isOk())
			.andExpect(jsonPath("$.score").value(3));
		mvc.perform(json(auth(post("/api/tests/" + id + "/finish"), t), finish)).andExpect(status().isConflict());

		mvc.perform(get("/api/leaderboard/wpm").param("layout", "en-us"))
			.andExpect(jsonPath("$[?(@.username == 'fatih')].value").value(3.0));
		mvc.perform(get("/api/leaderboard/streak")).andExpect(jsonPath("$[?(@.username == 'fatih')].value").value(1.0));
	}

	@Test
	void randomWordsComeFromTheSeededDictionary() throws Exception {
		mvc.perform(get("/api/words/random").param("lang", "tr").param("count", "20"))
			.andExpect(status().isOk())
			.andExpect(jsonPath("$.length()").value(20));
		mvc.perform(get("/api/words/random").param("lang", "de")).andExpect(status().isBadRequest());
	}

}
