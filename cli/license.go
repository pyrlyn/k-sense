package main

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// license is the license file of a source at the commit it was read at.
type license struct {
	// SPDX is the identifier of a license this tool knows, or "unknown" for a person to check.
	SPDX   string `json:"spdx"`
	File   string `json:"file,omitempty"`
	SHA256 string `json:"sha256,omitempty"`
}

const unknownLicense = "unknown"

var licenseFiles = []string{
	"LICENSE", "LICENSE.txt", "LICENSE.md", "LICENCE", "LICENCE.txt", "LICENCE.md", "COPYING", "COPYING.txt",
}

// licenseTexts are phrases that only the text of that license has. The first match counts.
var licenseTexts = []struct {
	spdx    string
	phrases []string
}{
	{"Apache-2.0", []string{"Apache License", "Version 2.0, January 2004"}},
	{"AGPL-3.0", []string{"GNU AFFERO GENERAL PUBLIC LICENSE", "Version 3, 19 November 2007"}},
	{"LGPL-3.0", []string{"GNU LESSER GENERAL PUBLIC LICENSE", "Version 3, 29 June 2007"}},
	{"GPL-3.0", []string{"GNU GENERAL PUBLIC LICENSE", "Version 3, 29 June 2007"}},
	{"GPL-2.0", []string{"GNU GENERAL PUBLIC LICENSE", "Version 2, June 1991"}},
	{"MPL-2.0", []string{"Mozilla Public License Version 2.0"}},
	{"BSD-3-Clause", []string{"Redistributions in binary form must reproduce", "Neither the name of"}},
	{"BSD-2-Clause", []string{"Redistributions in binary form must reproduce"}},
	{"ISC", []string{"Permission to use, copy, modify, and/or distribute this software for any purpose"}},
	{"MIT", []string{"Permission is hereby granted, free of charge, to any person obtaining a copy", "The above copyright notice and this permission notice shall be included"}},
}

func identifyLicense(text string) string {
	text = strings.Join(strings.Fields(text), " ")
next:
	for _, known := range licenseTexts {
		for _, phrase := range known.phrases {
			if !strings.Contains(text, phrase) {
				continue next
			}
		}
		return known.spdx
	}
	return unknownLicense
}

func readLicense(tree *treeReader) (license, error) {
	for _, name := range licenseFiles {
		text, found, err := tree.file(name)
		if err != nil {
			return license{}, err
		}
		if found {
			sum := sha256.Sum256([]byte(text))
			return license{SPDX: identifyLicense(text), File: name, SHA256: hex.EncodeToString(sum[:])}, nil
		}
	}
	return license{SPDX: unknownLicense}, nil
}
