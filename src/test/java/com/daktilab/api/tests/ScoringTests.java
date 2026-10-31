package com.daktilab.api.tests;

import static org.assertj.core.api.Assertions.assertThat;

import org.junit.jupiter.api.Test;

class ScoringTests {

	@Test
	void countsOnlyFullyTypedCorrectWords() {
		assertThat(Scoring.correctWords("ev su kedi", "ev su kedi")).isEqualTo(3);
		assertThat(Scoring.correctWords("ev su kedi", "ev sx kedi")).isEqualTo(2);
	}

	@Test
	void ignoresAWordUntilItsLastLetterIsTyped() {
		assertThat(Scoring.correctWords("ev su kedi", "ev su ked")).isEqualTo(2);
		assertThat(Scoring.correctWords("ev su kedi", "")).isZero();
	}

	@Test
	void comparesByPositionSoAMissedSpaceShiftsNothing() {
		assertThat(Scoring.correctWords("ev su", "evxsu")).isEqualTo(2);
	}

}
