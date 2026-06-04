package tximport

import "strings"

// Detect identifies the most plausible supported parser for raw file bytes.
func Detect(name string, raw []byte) (Parser, DetectorResult) {
	text := sampleText(raw)
	var matches []struct {
		parser Parser
		res    DetectorResult
	}
	for _, parser := range parserCatalog() {
		if res, ok := parser.Detect(name, raw, text); ok {
			matches = append(matches, struct {
				parser Parser
				res    DetectorResult
			}{parser: parser, res: res})
		}
	}
	if len(matches) == 1 {
		res := matches[0].res
		res.Status = "matched"
		return matches[0].parser, res
	}
	if len(matches) > 1 {
		reasons := make([]string, 0, len(matches))
		for _, match := range matches {
			reasons = append(reasons, match.res.FormatKey)
		}
		return nil, DetectorResult{
			Status:     "ambiguous",
			Confidence: "medium",
			Reasons:    reasons,
		}
	}
	if len(raw) == 0 {
		return nil, DetectorResult{Status: "invalid", Confidence: "none", Reasons: []string{"empty-file"}}
	}
	if strings.HasPrefix(strings.ToLower(name), ".") {
		name = "upload" + name
	}
	return nil, DetectorResult{Status: "unsupported", Confidence: "none", Reasons: []string{"no-supported-parser-matched"}}
}

func isOLEHeader(raw []byte) bool {
	return len(raw) >= 8 && raw[0] == 0xd0 && raw[1] == 0xcf && raw[2] == 0x11 && raw[3] == 0xe0 && raw[4] == 0xa1 && raw[5] == 0xb1 && raw[6] == 0x1a && raw[7] == 0xe1
}