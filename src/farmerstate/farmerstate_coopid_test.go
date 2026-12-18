package farmerstate

import "testing"

func TestStripCoopIDSaltSuffix(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"mycoop-ab12", "mycoop"},
		{"mycoop-0000", "mycoop"},
		{"my-coop-9z8y", "my-coop"},
		{"mycoop-abc", "mycoop-abc"},     // 3 chars, not 4
		{"mycoop-abcde", "mycoop-abcde"}, // 5 chars, not 4
		{"mycoop-ab!d", "mycoop-ab!d"},   // non-alphanumeric
		{"-abcd", "-abcd"},               // no prefix before '-'
		{"mycoop", "mycoop"},
	}

	for _, tc := range tests {
		if got := stripCoopIDSaltSuffix(tc.input); got != tc.want {
			t.Errorf("stripCoopIDSaltSuffix(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}
