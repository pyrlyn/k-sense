package main

import "regexp"

// secretPatterns are the shapes of credentials. A sample that matches one is left out whole:
// cutting out the match could leave the rest of a key behind.
var secretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY`),
	regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`),
	regexp.MustCompile(`\bgh[pousr]_[0-9A-Za-z]{36}|\bgithub_pat_[0-9A-Za-z_]{22}`),
	regexp.MustCompile(`\bglpat-[0-9A-Za-z_-]{20}`),
	regexp.MustCompile(`\bxox[abeoprs]-[0-9A-Za-z-]{10}`),
	regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}`),
	regexp.MustCompile(`\bnpm_[0-9A-Za-z]{36}`),
	regexp.MustCompile(`\b[rs]k_live_[0-9A-Za-z]{16}|\bsk-[0-9A-Za-z_-]{20}`),
	// A JSON Web Token: two parts that are encoded JSON objects, and a signature.
	regexp.MustCompile(`\beyJ[0-9A-Za-z_-]{8,}\.eyJ[0-9A-Za-z_-]{8,}\.[0-9A-Za-z_-]{8}`),
	// A password in a URL.
	regexp.MustCompile(`[a-z][a-z0-9+.-]*://[^\s/:@"'$<{]+:[^\s/@"'$<{]{3,}@`),
	// A name that says it is secret, given a literal value. A value from a variable passes.
	regexp.MustCompile(`(?i)(?:password|passwd|secret|token|api_?key|access_?key|private_?key)\w*["']?\s*(?::\s*\w+\??\s*)?[:=]\s*["'][^"'$<{\s]{8,}["']`),
}

func hasSecret(texts ...string) bool {
	for _, text := range texts {
		for _, pattern := range secretPatterns {
			if pattern.MatchString(text) {
				return true
			}
		}
	}
	return false
}
