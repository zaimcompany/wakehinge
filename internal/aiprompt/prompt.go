// Package aiprompt provides the text users can copy into an AI chat.
package aiprompt

import _ "embed"

//go:embed ai-prompt-en.txt
var english string

//go:embed ai-prompt-tr.txt
var turkish string

func Text(language string) string {
	if language == "tr" {
		return turkish
	}
	return english
}
