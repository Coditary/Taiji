package stt

import "strings"

// TranscriptionLanguage returns the language hint for STT backends.
// "auto" means automatic detection and must be omitted from backend requests.
func TranscriptionLanguage(language string) string {
	language = strings.TrimSpace(language)
	if language == "" || strings.EqualFold(language, "auto") {
		return ""
	}
	return language
}
