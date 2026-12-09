//go:build cgo && (darwin || windows || (linux && !android))

package editor

import (
	"math"
	"slices"
	"strings"
	"unicode"

	"onecut/internal/core/edit"
)

const defaultFillers = "嗯，啊，呃，额，那个，就是说，um，uh，erm，you know"

type speechCandidate struct {
	edit.Interval
	Text     string
	Repeated bool
}

func speechRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || r == '\'' || r == '’'
}

func appendSpeechWords(out []timedText, tokens []speechToken) []timedText {
	var word strings.Builder
	var timing timedText
	flush := func() {
		if word.Len() > 0 {
			timing.Text = word.String()
			out = append(out, timing)
			word.Reset()
		}
	}
	for _, token := range tokens {
		if strings.HasPrefix(token.Text, "[_") && strings.HasSuffix(token.Text, "_]") {
			continue
		}
		for _, r := range token.Text {
			if !speechRune(r) {
				flush()
				if strings.ContainsRune(".!?。！？", r) {
					out = append(out, timedText{})
				}
				continue
			}
			han := unicode.Is(unicode.Han, r)
			if han {
				flush()
			}
			if token.Offsets == nil {
				if word.Len() == 0 {
					timing = timedText{Start: -1, End: -1}
				} else {
					timing.End = -1
				}
			} else {
				if word.Len() == 0 {
					timing = timedText{Start: token.Offsets.From / 1000, End: token.Offsets.To / 1000}
				} else if timing.End >= 0 {
					timing.End = token.Offsets.To / 1000
				}
			}
			word.WriteRune(r)
			if han {
				flush()
			}
		}
	}
	flush()
	return out
}

func fillerPhrases(text string) [][]string {
	var phrases [][]string
	for part := range strings.FieldsFuncSeq(text, func(r rune) bool { return strings.ContainsRune(",，;；、\n", r) }) {
		words := appendSpeechWords(nil, []speechToken{{Text: part}})
		var keys []string
		for _, word := range words {
			if word.Text != "" {
				keys = append(keys, strings.ToLower(word.Text))
			}
		}
		if len(keys) > 0 {
			phrases = append(phrases, keys)
		}
	}
	slices.SortStableFunc(phrases, func(a, b []string) int { return len(b) - len(a) })
	return phrases
}

func speechText(words []timedText) string {
	var out strings.Builder
	for i, word := range words {
		if i > 0 && !strings.ContainsFunc(words[i-1].Text, isHan) && !strings.ContainsFunc(word.Text, isHan) {
			out.WriteByte(' ')
		}
		out.WriteString(word.Text)
	}
	return out.String()
}

func isHan(r rune) bool { return unicode.Is(unicode.Han, r) }

func speechCandidates(words []timedText, item edit.Item, fillers string) []speechCandidate {
	limit := float64(item.Duration) / edit.FPS
	valid := func(w timedText) bool {
		return w.Text != "" && w.Start >= 0 && w.End <= limit && w.End > w.Start
	}
	run := func(first, end int) bool {
		if end > len(words) {
			return false
		}
		for i := first; i < end; i++ {
			if !valid(words[i]) || i > first && (words[i].Start < words[i-1].Start || words[i].Start-words[i-1].End > .35) {
				return false
			}
		}
		return true
	}
	span := func(first, end int, repeated bool) speechCandidate {
		return speechCandidate{edit.Interval{
			Start: item.Start + int(math.Round(words[first].Start*edit.FPS)),
			End:   item.Start + int(math.Round(words[end-1].End*edit.FPS)),
		}, speechText(words[first:end]), repeated}
	}
	phrases := fillerPhrases(fillers)
	var out []speechCandidate
	for i := 0; i < len(words); {
		n := 0
		for _, phrase := range phrases {
			if run(i, i+len(phrase)) && slices.EqualFunc(words[i:i+len(phrase)], phrase, func(word timedText, key string) bool {
				return strings.EqualFold(word.Text, key)
			}) {
				n = len(phrase)
				break
			}
		}
		repeated := false
		if n == 0 {
			for width := min(12, (len(words)-i)/2); width >= 1; width-- {
				if run(i, i+2*width) && words[i+width-1].End <= words[i+width].Start &&
					slices.EqualFunc(words[i:i+width], words[i+width:i+2*width], func(a, b timedText) bool {
						return strings.EqualFold(a.Text, b.Text)
					}) {
					n, repeated = width, true
					break
				}
			}
		}
		if n == 0 {
			i++
			continue
		}
		// A Whisper token can contain more than one Han character. Its
		// timestamp cannot safely locate a cut inside the shared interval.
		leftClear := i == 0 || words[i-1].Text == "" || words[i-1].End <= words[i].Start
		rightClear := i+n == len(words) || words[i+n].Text == "" || words[i+n-1].End <= words[i+n].Start
		if candidate := span(i, i+n, repeated); leftClear && rightClear && candidate.End > candidate.Start {
			out = append(out, candidate)
		}
		i += n
	}
	return out
}

func alignIsolatedFillers(rows []speechCandidate, levels []float64, item edit.Item) {
	const floor = .008
	const neighbors = 5
	for i := range rows {
		row := &rows[i]
		if row.Repeated {
			continue
		}
		start, end := row.Start-item.Start, row.End-item.Start
		if start < 0 || end > len(levels) {
			continue
		}
		a, b := start, end
		low, high := max(0, start-neighbors), min(len(levels), end+neighbors)
		for a > low && levels[a-1] >= floor {
			a--
		}
		for b < high && levels[b] >= floor {
			b++
		}
		if a > 0 && a < len(levels) && b < len(levels) && levels[a-1] < floor && levels[b] < floor {
			row.Start, row.End = item.Start+a, item.Start+b
		}
	}
}
