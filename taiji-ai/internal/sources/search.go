package sources

import (
	"math"
	"strings"
	"unicode"
)

func tokenize(s string) []string {
	var out []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' {
			cur.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return out
}

type bm25Doc struct {
	sourceID  string
	title     string
	startLine int
	endLine   int
	text      string
	tf        map[string]int
	length    int
}

func scoreBM25(docs []bm25Doc, query string, topK int) []SearchHit {
	if len(docs) == 0 {
		return nil
	}
	qTokens := tokenize(query)
	if len(qTokens) == 0 {
		return nil
	}
	uniqueQ := make([]string, 0, len(qTokens))
	seenQ := map[string]struct{}{}
	for _, tok := range qTokens {
		if _, dup := seenQ[tok]; dup {
			continue
		}
		seenQ[tok] = struct{}{}
		uniqueQ = append(uniqueQ, tok)
	}

	df := map[string]int{}
	totalLen := 0
	for i := range docs {
		totalLen += docs[i].length
		for _, tok := range uniqueQ {
			if docs[i].tf[tok] > 0 {
				df[tok]++
			}
		}
	}
	avgLen := float64(totalLen) / float64(len(docs))
	if avgLen <= 0 {
		avgLen = 1
	}

	const k1 = 1.2
	const b = 0.75
	n := float64(len(docs))
	var hits []SearchHit
	for _, doc := range docs {
		score := 0.0
		for _, tok := range uniqueQ {
			freq := float64(doc.tf[tok])
			if freq <= 0 {
				continue
			}
			d := float64(df[tok])
			idf := math.Log(1.0 + (n-d+0.5)/(d+0.5))
			denom := freq + k1*(1.0-b+b*(float64(doc.length)/avgLen))
			score += idf * ((freq * (k1 + 1.0)) / denom)
		}
		if score <= 0 {
			continue
		}
		hits = append(hits, SearchHit{
			SourceID:  doc.sourceID,
			Title:     doc.title,
			StartLine: doc.startLine,
			EndLine:   doc.endLine,
			Snippet:   makeSnippet(doc.text, 280),
			Score:     score,
			Via:       "bm25",
		})
	}
	sortSearchHits(hits)
	if topK > 0 && len(hits) > topK {
		hits = hits[:topK]
	}
	return hits
}

func makeSnippet(text string, maxChars int) string {
	s := strings.TrimSpace(text)
	if maxChars <= 0 || len(s) <= maxChars {
		return s
	}
	return strings.TrimSpace(s[:maxChars]) + "..."
}

func sortSearchHits(hits []SearchHit) {
	for i := 1; i < len(hits); i++ {
		for j := i; j > 0 && hits[j].Score > hits[j-1].Score; j-- {
			hits[j], hits[j-1] = hits[j-1], hits[j]
		}
	}
}
