package com.daktilab.api;

import org.springframework.boot.SpringApplication;

public class TestDaktilabApiApplication {

	public static void main(String[] args) {
		SpringApplication.from(DaktilabApiApplication::main).with(TestcontainersConfiguration.class).run(args);
	}

}
