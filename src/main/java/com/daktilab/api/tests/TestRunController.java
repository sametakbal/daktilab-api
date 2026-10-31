package com.daktilab.api.tests;

import java.util.Map;
import java.util.UUID;

import com.daktilab.api.tests.TestRunService.Run;
import jakarta.validation.Valid;
import jakarta.validation.constraints.NotNull;
import org.springframework.security.core.annotation.AuthenticationPrincipal;
import org.springframework.security.oauth2.jwt.Jwt;
import org.springframework.web.bind.annotation.PathVariable;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RestController;

@RestController
@RequestMapping("/api/tests")
public class TestRunController {

	public record StartRequest(@NotNull String lang, @NotNull String layout) {
	}

	public record FinishRequest(@NotNull String typed, double accuracy) {
	}

	private final TestRunService tests;

	public TestRunController(TestRunService tests) {
		this.tests = tests;
	}

	@PostMapping
	public Run start(@AuthenticationPrincipal Jwt jwt, @Valid @RequestBody StartRequest body) {
		return tests.start(UUID.fromString(jwt.getSubject()), body.lang(), body.layout());
	}

	@PostMapping("/{id}/finish")
	public Map<String, Integer> finish(@AuthenticationPrincipal Jwt jwt, @PathVariable UUID id, @Valid @RequestBody FinishRequest body) {
		return Map.of("score", tests.finish(UUID.fromString(jwt.getSubject()), id, body.typed(), body.accuracy()));
	}

}
