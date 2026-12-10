package main

import "path/filepath"

// The UI preference belongs to the desktop, so switching does not touch the
// background service or its power and AI signal preferences.
func winLanguage() desktopLanguage {
	dir, err := dataDir()
	if err == nil {
		var language desktopLanguage
		if readJSON(filepath.Join(dir, "language.json"), &language) == nil && (language == desktopEnglish || language == desktopTurkish) {
			return language
		}
	}
	id, _, _ := winDefaultUILanguage.Call()
	return winLanguageForID(id)
}

func winLanguageForID(id uintptr) desktopLanguage {
	// PRIMARYLANGID discards regional and sublanguage bits of a Windows LANGID.
	if id&0x3ff == 0x1f {
		return desktopTurkish
	}
	return desktopEnglish
}

func winSaveLanguage(language desktopLanguage) error {
	dir, err := dataDir()
	if err != nil {
		return err
	}
	return writeJSON(filepath.Join(dir, "language.json"), language)
}
