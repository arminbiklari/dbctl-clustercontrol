package ai

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// reScore extracts the integer from the model's required "SCORE: <n>" line.
// The leading boundary keeps it from also eating the SUBSCORES line.
var reScore = regexp.MustCompile(`(?im)^\s*SCORE:\s*(\d{1,3})`)

// reSubscores captures the payload of the "SUBSCORES: k=v k=v ..." line; the
// pairs inside it are extracted by reSubscorePair.
var (
	reSubscores    = regexp.MustCompile(`(?im)^\s*SUBSCORES:\s*(.+)$`)
	reSubscorePair = regexp.MustCompile(`([a-z_]+)\s*=\s*(\d{1,3})`)
	reRationale    = regexp.MustCompile(`(?im)^\s*RATIONALE:\s*`)
)

// Prose fallbacks for models that ignore the rigid "SCORE/SUBSCORES" format and
// answer in free text (e.g. "Overall Health Score: 0", "- Performance: 0 ...").
var (
	reScoreProse    = regexp.MustCompile(`(?im)(?:overall\s+)?health\s*score\s*[:=]?\s*(\d{1,3})`)
	reScoreGeneric  = regexp.MustCompile(`(?im)\bscore\s*[:=]\s*(\d{1,3})`)
	reSubscoreProse = regexp.MustCompile(`(?im)^\s*[-*]?\s*(performance|schema|security|config|capacity)\s*[:=]\s*(\d{1,3})`)
)

// subscoreCategories is the fixed set of per-category scores the prompt requests.
var subscoreCategories = map[string]bool{
	"performance": true, "schema": true, "security": true, "config": true, "capacity": true,
}

// scoreMaxTokens caps the score completion. The reply is three short lines
// (SCORE/SUBSCORES/RATIONALE), so a tight budget cuts quota use and stops a
// reasoning model from rambling a multi-thousand-token essay.
const scoreMaxTokens int64 = 1024

// Score is the result of the scheduled performance-score job for one node.
type Score struct {
	Score     int             `json:"score"` // 0-100
	Subscores map[string]int  `json:"subscores,omitempty"`
	Rationale string          `json:"rationale"`
	Model     string          `json:"model"`
	Usage     Usage           `json:"usage"`
	Redaction RedactionReport `json:"redaction"`
	// Found is false when the model reply contained no parseable score at all.
	// A genuine 0 (critical) sets Found=true; a parse failure sets Found=false so
	// callers can skip persisting a misleading 0.
	Found bool `json:"-"`
}

// Score computes an LLM-assisted 0-100 performance score plus a short rationale.
// It gathers the full evidence set (TopicAll, unrestricted — the score job runs
// in system context, not on behalf of a user) and uses the compact score prompt.
// Aliases in the rationale are restored before it is returned (and persisted).
func (a *Advisor) Score(ctx context.Context, cluster, node string) (*Score, error) {
	bundle, err := a.source.Gather(ctx, cluster, node, TopicAll, nil)
	if err != nil {
		return nil, fmt.Errorf("ai score: gather evidence: %w", err)
	}

	fw := NewFirewall()
	user := buildScorePrompt(bundle, fw)

	text, usage, err := a.client.CompleteWithMaxTokens(ctx, scoreSystemPrompt, user, scoreMaxTokens)
	if err != nil {
		return nil, fmt.Errorf("ai score: %w", err)
	}
	if usage.Truncated() {
		a.log.Warn().Str("cluster", cluster).Str("node", node).
			Msg("ai score: reply truncated by token limit — raise ai.max_tokens")
	}

	score, subscores, rationale, found := parseScore(text)
	return &Score{
		Score:     score,
		Subscores: subscores,
		Rationale: fw.Restore(rationale),
		Model:     a.client.Model(),
		Usage:     usage,
		Redaction: fw.Report(),
		Found:     found,
	}, nil
}

// parseScore extracts the overall score, per-category sub-scores and rationale
// from the model reply. Scores are clamped to 0-100; unknown sub-score keys are
// dropped. The rationale is whatever remains once the structured lines are
// stripped (the whole reply if the model ignored the format). found is false when
// no parseable score was present at all, so callers can distinguish a genuine 0
// (critical) from a model that simply ignored the format.
func parseScore(text string) (score int, subscores map[string]int, rationale string, found bool) {
	clamp := func(n int) int {
		if n < 0 {
			return 0
		}
		if n > 100 {
			return 100
		}
		return n
	}
	// matchScore runs re and clamps its first capture; reports whether it matched.
	matchScore := func(re *regexp.Regexp) (int, bool) {
		if m := re.FindStringSubmatch(text); m != nil {
			if n, err := strconv.Atoi(m[1]); err == nil {
				return clamp(n), true
			}
		}
		return 0, false
	}

	// Strict "SCORE: n" first, then prose fallbacks for non-compliant models.
	if score, found = matchScore(reScore); !found {
		if score, found = matchScore(reScoreProse); !found {
			score, found = matchScore(reScoreGeneric)
		}
	}

	addSub := func(key string, n int) {
		key = strings.ToLower(key)
		if !subscoreCategories[key] {
			return
		}
		if subscores == nil {
			subscores = map[string]int{}
		}
		subscores[key] = clamp(n)
	}
	// Strict "SUBSCORES: k=v k=v" line first.
	if m := reSubscores.FindStringSubmatch(text); m != nil {
		for _, pair := range reSubscorePair.FindAllStringSubmatch(m[1], -1) {
			if n, err := strconv.Atoi(pair[2]); err == nil {
				addSub(pair[1], n)
			}
		}
	}
	// Prose fallback: per-category lines anywhere in the reply (fills gaps only).
	for _, pair := range reSubscoreProse.FindAllStringSubmatch(text, -1) {
		if _, ok := subscores[strings.ToLower(pair[1])]; ok {
			continue
		}
		if n, err := strconv.Atoi(pair[2]); err == nil {
			addSub(pair[1], n)
		}
	}

	// Extract the RATIONALE: line value specifically so we don't swallow the
	// entire reply when the model ignores the "3 lines only" instruction.
	if loc := reRationale.FindStringIndex(text); loc != nil {
		after := text[loc[1]:]
		// Take only up to the next newline (the RATIONALE must be on one line).
		if nl := strings.IndexByte(after, '\n'); nl >= 0 {
			after = after[:nl]
		}
		rationale = strings.TrimSpace(after)
	}
	if rationale == "" {
		// Fallback: model ignored format entirely — strip structured lines and cap.
		rationale = reScore.ReplaceAllString(text, "")
		rationale = reSubscores.ReplaceAllString(rationale, "")
		rationale = strings.TrimSpace(rationale)
	}
	// Hard-cap to 2 sentences regardless of model compliance.
	rationale = capToSentences(rationale, 2)
	return score, subscores, rationale, found
}

// capToSentences truncates s to at most max complete sentences. A sentence
// boundary is a '.', '!' or '?' followed by whitespace or end of string — so a
// decimal like "25.9" or "38.4" does not count as a sentence end.
func capToSentences(s string, max int) string {
	s = strings.TrimSpace(s)
	runes := []rune(s)
	count := 0
	for i, ch := range runes {
		if ch != '.' && ch != '!' && ch != '?' {
			continue
		}
		// Not a boundary if the next rune is a digit (e.g. the '.' in "25.9").
		next := rune(0)
		if i+1 < len(runes) {
			next = runes[i+1]
		}
		if next != 0 && !unicode.IsSpace(next) {
			continue
		}
		count++
		if count >= max {
			return strings.TrimSpace(string(runes[:i+1]))
		}
	}
	return s
}
