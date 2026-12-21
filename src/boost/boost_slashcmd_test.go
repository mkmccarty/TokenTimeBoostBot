package boost

import (
	"reflect"
	"testing"
)

func TestParseFarmerInput(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  []ParsedFarmer
	}{
		{
			name:  "empty input",
			input: "",
			want:  nil,
		},
		{
			name:  "single guest",
			input: "Bob",
			want:  []ParsedFarmer{{Guest: "Bob"}},
		},
		{
			name:  "single mention",
			input: "<@123456789>",
			want:  []ParsedFarmer{{Mention: "<@123456789>"}},
		},
		{
			name:  "mixed multiple",
			input: "Alice, <@987654321>, Charlie",
			want: []ParsedFarmer{
				{Guest: "Alice"},
				{Mention: "<@987654321>"},
				{Guest: "Charlie"},
			},
		},
		{
			name:  "with extra spaces and empty elements",
			input: "  Dave  ,, <@111222333> , ",
			want: []ParsedFarmer{
				{Guest: "Dave"},
				{Mention: "<@111222333>"},
			},
		},
		{
			name:  "multiple mentions no spaces",
			input: "<@987654321><@123456789> <@111222333>,<@444555666>",
			want: []ParsedFarmer{
				{Mention: "<@987654321>"},
				{Mention: "<@123456789>"},
				{Mention: "<@111222333>"},
				{Mention: "<@444555666>"},
			},
		},
		{
			name:  "all mentions no separators at all",
			input: "<@987654321><@!123456789><@111222333>",
			want: []ParsedFarmer{
				{Mention: "<@987654321>"},
				{Mention: "<@!123456789>"},
				{Mention: "<@111222333>"},
			},
		},
		{
			name:  "all mentions space separated",
			input: "<@987654321> <@123456789>",
			want: []ParsedFarmer{
				{Mention: "<@987654321>"},
				{Mention: "<@123456789>"},
			},
		},
		{
			name:  "multi-word guest names preserved with commas",
			input: "John Doe, Jane Smith",
			want: []ParsedFarmer{
				{Guest: "John Doe"},
				{Guest: "Jane Smith"},
			},
		},
		{
			name:  "single multi-word guest name not split on space",
			input: "Alice Bob Charlie",
			want: []ParsedFarmer{
				{Guest: "Alice Bob Charlie"},
			},
		},
		{
			name:  "comma separated guests and unseparated mention segment",
			input: "Alice, Bob Charlie, <@123456789><@987654321>, Dave",
			want: []ParsedFarmer{
				{Guest: "Alice"},
				{Guest: "Bob Charlie"},
				{Mention: "<@123456789>"},
				{Mention: "<@987654321>"},
				{Guest: "Dave"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ParseFarmerInput(tt.input); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ParseFarmerInput() = %v, want %v", got, tt.want)
			}
		})
	}
}
