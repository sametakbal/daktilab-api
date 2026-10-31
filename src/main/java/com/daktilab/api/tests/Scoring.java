package com.daktilab.api.tests;

/** Same rule as correctWords() in the frontend's typing engine. */
final class Scoring {

	private Scoring() {
	}

	/** A word counts once its last letter is typed and every character at those positions matches. */
	static int correctWords(String passage, String typed) {
		int score = 0;
		int off = 0;
		for (String word : passage.split(" ")) {
			if (typed.length() < off + word.length()) break;
			if (typed.startsWith(word, off)) score++;
			off += word.length() + 1;
		}
		return score;
	}

}
