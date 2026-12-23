package tts

import (
	"html"
	"net/url"
	"regexp"
	"strings"
)

var (
	reHTMLComment   = regexp.MustCompile(`(?s)<!--.*?-->`)
	reHTMLTag       = regexp.MustCompile(`(?s)<[^>]+>`)
	rePersonaOpen   = regexp.MustCompile(`\[\[\[PERSONA[^\]]*\]\]\]`)
	rePersonaClose  = regexp.MustCompile(`\[\[\[END\]\]\]`)
	reImageMD       = regexp.MustCompile(`!\[([^\]]*)\]\([^)]+\)`)
	reLinkMD        = regexp.MustCompile(`\[([^\]]+)\]\([^)]+\)`)
	reRefLinkMD     = regexp.MustCompile(`\[([^\]]+)\]\[[^\]]*\]`)
	reBareURL       = regexp.MustCompile(`https?://[^\s<>()]+`)
	reInlineCode    = regexp.MustCompile("`([^`]+)`")
	reHeading       = regexp.MustCompile(`^\s{0,3}#{1,6}\s+`)
	reBlockquote    = regexp.MustCompile(`^\s{0,3}>\s?`)
	reHRule         = regexp.MustCompile(`^\s*([-*_])(?:\s*[-*_]){2,}\s*$`)
	reTableSep      = regexp.MustCompile(`^\s*\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)+\|?\s*$`)
	reTaskBullet    = regexp.MustCompile(`^\s*[-*+]\s+\[[ xX]\]\s+`)
	reBullet        = regexp.MustCompile(`^\s*[-*+]\s+`)
	reNumbered      = regexp.MustCompile(`^\s*\d+[.)]\s+`)
	reBoldItalic    = regexp.MustCompile(`\*\*\*([^*]+)\*\*\*|___([^_]+)___`)
	reBold          = regexp.MustCompile(`\*\*([^*]+)\*\*|__([^_]+)__`)
	reItalicStar    = regexp.MustCompile(`\*([^*\n]+)\*`)
	reItalicUnder   = regexp.MustCompile(`(^|[\s(])_([^_\n]+)_($|[\s).,!?:;])`)
	reStrike        = regexp.MustCompile(`~~([^~]+)~~`)
	reMultiSpace    = regexp.MustCompile(`[ \t]+`)
	reMultiPunct    = regexp.MustCompile(`([.!?])\s*[.!?]+`)
	reSpaceBeforeP  = regexp.MustCompile(`\s+([,.;:!?])`)
	reDecorGlyphs   = regexp.MustCompile(`[─│├╰┌┐└┘┬┴┼═║╔╗╚╝✓✗×▸▾‹›•·▪▸▶■□●○★☆]+`)
)

// ToSpokenScript converts Markdown assistant output into a natural, clean script
// suitable for text-to-speech playback without reading raw syntax or code dumps.
func ToSpokenScript(markdown, language string) string {
	text := strings.ReplaceAll(markdown, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = reHTMLComment.ReplaceAllString(text, " ")
	text = rePersonaOpen.ReplaceAllString(text, "\n")
	text = rePersonaClose.ReplaceAllString(text, "\n")
	text = html.UnescapeString(text)

	isGerman := isGermanLang(language, text)
	lines := strings.Split(text, "\n")
	var out []string

	inFence := false
	fenceChar := byte(0)
	fenceLang := ""

	for _, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if !inFence {
			if ch, lang, ok := parseFenceStart(trimmed); ok {
				inFence = true
				fenceChar = ch
				fenceLang = lang
				continue
			}
		} else {
			if isFenceEnd(trimmed, fenceChar) {
				out = append(out, codeBlockCue(fenceLang, isGerman))
				inFence = false
				fenceChar = 0
				fenceLang = ""
			}
			continue
		}

		if trimmed == "" || reHRule.MatchString(trimmed) || reTableSep.MatchString(trimmed) {
			continue
		}

		// Handle Markdown table rows cleanly as comma-separated phrases.
		if strings.HasPrefix(trimmed, "|") && strings.HasSuffix(trimmed, "|") && strings.Count(trimmed, "|") >= 2 {
			cells := strings.Split(strings.Trim(trimmed, "|"), "|")
			var cleaned []string
			for _, cell := range cells {
				c := cleanInlineMarkdown(cell)
				if c != "" {
					cleaned = append(cleaned, c)
				}
			}
			if len(cleaned) > 0 {
				out = append(out, ensureTerminalPunct(strings.Join(cleaned, ", ")))
			}
			continue
		}

		line := raw
		isHeading := reHeading.MatchString(line)
		isList := reTaskBullet.MatchString(line) || reBullet.MatchString(line) || reNumbered.MatchString(line)
		line = reHeading.ReplaceAllString(line, "")
		line = reBlockquote.ReplaceAllString(line, "")
		line = reTaskBullet.ReplaceAllString(line, "")
		line = reBullet.ReplaceAllString(line, "")
		line = reNumbered.ReplaceAllString(line, "")

		line = cleanInlineMarkdown(line)
		if line == "" {
			continue
		}
		if isHeading || isList {
			line = ensureTerminalPunct(line)
		}
		out = append(out, line)
	}

	if inFence {
		out = append(out, codeBlockCue(fenceLang, isGerman))
	}

	joined := strings.Join(out, " ")
	joined = reMultiSpace.ReplaceAllString(joined, " ")
	joined = reSpaceBeforeP.ReplaceAllString(joined, "$1")
	joined = reMultiPunct.ReplaceAllString(joined, "$1")
	return strings.TrimSpace(joined)
}

func cleanInlineMarkdown(s string) string {
	s = reHTMLTag.ReplaceAllString(s, " ")
	s = reImageMD.ReplaceAllStringFunc(s, func(match string) string {
		m := reImageMD.FindStringSubmatch(match)
		if len(m) > 1 {
			return strings.TrimSpace(m[1])
		}
		return ""
	})
	s = reLinkMD.ReplaceAllString(s, "$1")
	s = reRefLinkMD.ReplaceAllString(s, "$1")
	s = reBareURL.ReplaceAllStringFunc(s, spokenHostFromURL)
	s = reInlineCode.ReplaceAllString(s, "$1")
	s = reBoldItalic.ReplaceAllStringFunc(s, firstGroup)
	s = reBold.ReplaceAllStringFunc(s, firstGroup)
	s = reItalicStar.ReplaceAllString(s, "$1")
	s = reItalicUnder.ReplaceAllString(s, "$1$2$3")
	s = reStrike.ReplaceAllString(s, "$1")
	s = reDecorGlyphs.ReplaceAllString(s, " ")
	// Strip stray markdown emphasis markers left behind.
	s = strings.ReplaceAll(s, "`", "")
	s = strings.ReplaceAll(s, "**", "")
	s = strings.ReplaceAll(s, "~~", "")
	s = strings.ReplaceAll(s, "\u00a0", " ")
	s = reMultiSpace.ReplaceAllString(s, " ")
	s = reSpaceBeforeP.ReplaceAllString(s, "$1")
	return strings.TrimSpace(s)
}

func parseFenceStart(trimmed string) (byte, string, bool) {
	if strings.HasPrefix(trimmed, "```") {
		return '`', cleanFenceLang(strings.TrimPrefix(trimmed, "```")), true
	}
	if strings.HasPrefix(trimmed, "~~~") {
		return '~', cleanFenceLang(strings.TrimPrefix(trimmed, "~~~")), true
	}
	return 0, "", false
}

func isFenceEnd(trimmed string, ch byte) bool {
	marker := strings.Repeat(string(ch), 3)
	return strings.HasPrefix(trimmed, marker) && strings.Trim(trimmed, string(ch)+" \t") == ""
}

func cleanFenceLang(rest string) string {
	rest = strings.Trim(rest, "`~ \t")
	if i := strings.IndexAny(rest, " \t{"); i >= 0 {
		rest = rest[:i]
	}
	if len(rest) > 24 {
		return ""
	}
	return strings.TrimSpace(rest)
}

func codeBlockCue(lang string, isGerman bool) string {
	lang = strings.TrimSpace(lang)
	if isGerman {
		if lang != "" {
			return "Codeblock in " + spokenLangName(lang) + "."
		}
		return "Codeblock."
	}
	if lang != "" {
		return spokenLangName(lang) + " code block."
	}
	return "Code block."
}

func spokenLangName(lang string) string {
	switch strings.ToLower(lang) {
	case "js", "javascript":
		return "JavaScript"
	case "ts", "typescript":
		return "TypeScript"
	case "py", "python":
		return "Python"
	case "sh", "bash", "zsh", "shell":
		return "Shell"
	case "cpp", "c++":
		return "C++"
	case "yml", "yaml":
		return "YAML"
	case "json":
		return "JSON"
	case "go", "golang":
		return "Go"
	default:
		return lang
	}
}

func spokenHostFromURL(raw string) string {
	rawTrim := strings.TrimRight(raw, ".,;:!?)")
	u, err := url.Parse(rawTrim)
	if err != nil || u.Host == "" {
		return ""
	}
	host := strings.TrimPrefix(u.Host, "www.")
	return host
}

func firstGroup(match string) string {
	if sub := reBoldItalic.FindStringSubmatch(match); sub != nil {
		if sub[1] != "" {
			return sub[1]
		}
		return sub[2]
	}
	if sub := reBold.FindStringSubmatch(match); sub != nil {
		if sub[1] != "" {
			return sub[1]
		}
		return sub[2]
	}
	return match
}

func ensureTerminalPunct(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	last := s[len(s)-1]
	if last == '.' || last == '!' || last == '?' || last == ':' || last == ';' {
		return s
	}
	return s + "."
}

func isGermanLang(lang, text string) bool {
	l := strings.ToLower(strings.TrimSpace(lang))
	if strings.HasPrefix(l, "de") {
		return true
	}
	if l != "" && l != "auto" {
		return false
	}
	lower := strings.ToLower(text)
	for _, marker := range []string{" und ", " ist ", " nicht ", " bitte ", " das ", " für ", "ä", "ö", "ü", "ß"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}
