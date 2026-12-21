package boost

import (
	"regexp"
	"strings"
	"unicode"
)

var mentionEscapeReplacer = strings.NewReplacer(
	`\\u003c`, "<",
	`\\u003e`, ">",
	`\\u003C`, "<",
	`\\u003E`, ">",
	`\u003c`, "<",
	`\u003e`, ">",
	`\u003C`, "<",
	`\u003E`, ">",
)

var userMentionRegex = regexp.MustCompile(`<@!?(\d+)>`)

func normalizeMentionSyntax(value string) string {
	return mentionEscapeReplacer.Replace(strings.TrimSpace(value))
}

func parseMentionUserID(value string) (string, bool) {
	normalized := normalizeMentionSyntax(value)
	matches := userMentionRegex.FindStringSubmatch(normalized)
	if len(matches) != 2 {
		return "", false
	}
	return matches[1], true
}

func normalizeUserIDInput(value string) string {
	if userID, ok := parseMentionUserID(value); ok {
		return userID
	}
	return normalizeMentionSyntax(value)
}

// extractAllMentionsOnly returns all user mentions in value if the string consists
// solely of user mentions (optionally separated by whitespace, commas, or semicolons).
func extractAllMentionsOnly(value string) ([]string, bool) {
	normalized := normalizeMentionSyntax(value)
	if normalized == "" {
		return nil, false
	}
	matches := userMentionRegex.FindAllString(normalized, -1)
	if len(matches) == 0 {
		return nil, false
	}
	remainder := userMentionRegex.ReplaceAllString(normalized, "")
	remainder = strings.TrimFunc(remainder, func(r rune) bool {
		return unicode.IsSpace(r) || r == ',' || r == ';'
	})
	if remainder != "" {
		return nil, false
	}
	return matches, true
}
