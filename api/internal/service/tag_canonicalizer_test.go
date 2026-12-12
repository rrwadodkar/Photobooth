package service

import (
	"reflect"
	"testing"
)

func TestCanonicalizeAITags_ClubsSynonymsDropsNoiseAndCapsCount(t *testing.T) {
	raw := []string{
		"Photography",
		"Celebration",
		"cultural_event",
		"Traditional Attire",
		"indian_attire",
		"Saree",
		"Indoor Setting",
		"daytime",
		"lighting",
		"Indian Wedding",
		"group of people in colorful dress",
	}

	got := CanonicalizeAITags(raw)
	want := []string{"celebration", "gathering", "traditional attire", "indoor"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("CanonicalizeAITags() = %#v, want %#v", got, want)
	}
}

func TestCanonicalizeAITags_PreservesCleanShortAndCustomTags(t *testing.T) {
	raw := []string{"e2e_sunset", "vacation", "beach", "sunset"}
	got := CanonicalizeAITags(raw)
	want := []string{"e2e_sunset", "vacation", "beach", "sunset"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("CanonicalizeAITags() = %#v, want %#v", got, want)
	}
}

func TestExtractTagsFromDescription_RecoversKeyTagsWhenJSONMissing(t *testing.T) {
	desc := "An indoor scene where a man performs a traditional Indian dance wearing kurta and sari during a ceremony."
	got := ExtractTagsFromDescription(desc)
	if len(got) == 0 || len(got) > maxAITagsPerPhoto {
		t.Fatalf("expected 1..%d extracted tags, got %#v", maxAITagsPerPhoto, got)
	}
	hasAttire := false
	for _, tag := range got {
		if tag == "traditional attire" {
			hasAttire = true
		}
	}
	if !hasAttire {
		t.Fatalf("expected traditional attire extracted from %q, got %#v", desc, got)
	}
}
