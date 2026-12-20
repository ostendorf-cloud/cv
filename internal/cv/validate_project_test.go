// SPDX-License-Identifier: LicenseRef-Proprietary

package cv

import (
	"strings"
	"testing"
)

// TestValidateProjectCategoryAndEmoji proves a project needs a category and
// that an emoji, when set, is not ASCII text.
func TestValidateProjectCategoryAndEmoji(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		category string
		emoji    string
		wantErr  string
	}{
		{name: "a category without an emoji", category: "Tools"},
		{name: "a category with an emoji", category: "Tools", emoji: "🧩"},
		{name: "a joined emoji", category: "Tools", emoji: "👩‍💻"},
		{name: "no category", wantErr: "category"},
		{name: "a blank category", category: "  ", wantErr: "category"},
		{name: "text as emoji", category: "Tools", emoji: "go", wantErr: "emoji"},
		{name: "an emoji with a letter", category: "Tools", emoji: "🧩x", wantErr: "emoji"},
		{name: "an emoji with a space", category: "Tools", emoji: "🧩 ", wantErr: "emoji"},
		{name: "a digit", category: "Tools", emoji: "1", wantErr: "emoji"},
		{name: "punctuation", category: "Tools", emoji: "#", wantErr: "emoji"},
		// Only ASCII is checked. Several emoji pass, the standard library has
		// no grapheme segmentation to count them.
		{name: "two emoji pass", category: "Tools", emoji: "🧩🚀"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			doc := validDocument()
			doc.Projects[0].Category = tc.category
			doc.Projects[0].Emoji = tc.emoji
			err := Validate(doc, "test")
			switch {
			case tc.wantErr == "" && err != nil:
				t.Fatalf("Validate() error = %v, want nil", err)
			case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
				t.Fatalf("Validate() error = %v, want it to name %q", err, tc.wantErr)
			}
		})
	}
}

// TestDriftProjectCategoryAndEmoji proves the two files agree on the grouping
// of a project, so the README block does not depend on the language.
func TestDriftProjectCategoryAndEmoji(t *testing.T) {
	t.Parallel()

	project := func(category, emoji string) Document {
		return Document{Projects: []ProjectEntry{{ID: "p", GithubRepo: "a/b", Description: "d", Category: category, Emoji: emoji}}}
	}
	if err := Drift(project("Tools", "🧩"), project("Tools", "🧩")); err != nil {
		t.Errorf("equal files: Drift() = %v, want nil", err)
	}
	err := Drift(project("Werkzeuge", "🧩"), project("Tools", "🧩"))
	if err == nil || !strings.Contains(err.Error(), `projects "p" has category "Werkzeuge" in the German file but "Tools"`) {
		t.Errorf("a differing category: Drift() = %v", err)
	}
	err = Drift(project("Tools", ""), project("Tools", "🧩"))
	if err == nil || !strings.Contains(err.Error(), `projects "p" has emoji "" in the German file but "🧩"`) {
		t.Errorf("a differing emoji: Drift() = %v", err)
	}
}
