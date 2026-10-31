package com.daktilab.api.words;

import java.util.List;

import jakarta.validation.constraints.Pattern;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RequestParam;
import org.springframework.web.bind.annotation.RestController;

/** Words for unranked one-minute tests; the client falls back to its bundled lists when this is empty. */
@RestController
@RequestMapping("/api/words")
public class WordsController {

	private final WordRepository words;

	public WordsController(WordRepository words) {
		this.words = words;
	}

	@GetMapping("/random")
	public List<String> random(@RequestParam @Pattern(regexp = "tr|en") String lang, @RequestParam(defaultValue = "800") int count) {
		return words.random(lang, count);
	}

}
