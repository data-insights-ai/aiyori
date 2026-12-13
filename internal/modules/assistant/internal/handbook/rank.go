// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

package handbook

import (
	"cmp"
	"math"
	"slices"

	"github.com/data-insights-ai/aiyori/internal/chat/search"
)

// BM25's parameters, as most search engines set them.
const (
	k1 = 1.2
	b  = 0.75
)

// ranked are the at most limit sections that match words of question,
// best first by BM25 over the sections given: a word found in few
// sections counts more than one found in most, so "how" or "die" weigh
// little without a list of stop words. A word matches as the message
// search matches it, by the start of a word, lower case and without
// accents.
func ranked(sections []section, question string, limit int) []section {
	words := search.Words(question)
	if len(sections) == 0 || len(words) == 0 {
		return nil
	}
	total := 0
	for _, s := range sections {
		total += len(s.words)
	}
	average := float64(total) / float64(len(sections))
	scores := make([]float64, len(sections))
	for _, w := range slices.Compact(slices.Sorted(slices.Values(words))) {
		counts, found := matches(sections, w)
		idf := math.Log(1 + (float64(len(sections)-found)+0.5)/(float64(found)+0.5))
		for i, n := range counts {
			tf := float64(n)
			scores[i] += idf * tf * (k1 + 1) / (tf + k1*(1-b+b*float64(len(sections[i].words))/average))
		}
	}
	return best(sections, scores, limit)
}

// matches counts the words of each section that match w, and in how
// many sections it is found.
func matches(sections []section, w string) (counts []int, found int) {
	counts = make([]int, len(sections))
	for i, s := range sections {
		for _, sw := range s.words {
			if search.WordMatches(sw, w) {
				counts[i]++
			}
		}
		if counts[i] > 0 {
			found++
		}
	}
	return counts, found
}

// best are the at most limit sections that scored, highest first.
func best(sections []section, scores []float64, limit int) []section {
	order := make([]int, 0, len(sections))
	for i, score := range scores {
		if score > 0 {
			order = append(order, i)
		}
	}
	slices.SortStableFunc(order, func(x, y int) int { return cmp.Compare(scores[y], scores[x]) })
	out := make([]section, 0, min(limit, len(order)))
	for _, i := range order[:min(limit, len(order))] {
		out = append(out, sections[i])
	}
	return out
}
