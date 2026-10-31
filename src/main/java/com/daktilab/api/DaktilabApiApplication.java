package com.daktilab.api;

import java.util.Arrays;

import com.daktilab.api.words.WordImporter;
import org.springframework.boot.SpringApplication;
import org.springframework.boot.autoconfigure.SpringBootApplication;
import org.springframework.boot.context.properties.ConfigurationPropertiesScan;

@SpringBootApplication
@ConfigurationPropertiesScan
public class DaktilabApiApplication {

	public static void main(String[] args) {
		// `import-words <tr|en> <file>` loads a dictionary into the database instead of starting the server.
		if (args.length > 0 && args[0].equals("import-words")) {
			System.exit(WordImporter.run(Arrays.copyOfRange(args, 1, args.length)));
		}
		SpringApplication.run(DaktilabApiApplication.class, args);
	}

}
