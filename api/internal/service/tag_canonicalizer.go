package service

import (
	"regexp"
	"strings"
)

var nonAlphaSpaceRe = regexp.MustCompile(`[_-]+`)

// canonicalExactTags maps common overlapping AI vision tags directly to concise key tags.
var canonicalExactTags = map[string]string{
	"celebration":  "celebration",
	"celebrations": "celebration",
	"celebratory":  "celebration",
	"festive":      "celebration",
	"festival":     "celebration",
	"festivals":    "celebration",
	"party":        "celebration",
	"birthday":     "celebration",

	"gathering":      "gathering",
	"cultural event": "gathering",
	"social event":   "gathering",
	"event":          "gathering",
	"events":     "gathering",
	"community":  "gathering",
	"social":     "gathering",
	"attendees":  "gathering",
	"banquet hall": "gathering",

	"tradition":    "tradition",
	"traditional":  "tradition",
	"culture":      "tradition",
	"cultural":     "tradition",
	"ceremony":     "tradition",
	"ceremonial":   "tradition",
	"ritual":       "tradition",
	"rituals":      "tradition",
	"religion":     "tradition",
	"religious":    "tradition",
	"spiritual":    "tradition",
	"spirituality": "tradition",
	"prayer":       "tradition",
	"blessing":     "tradition",
	"blessings":    "tradition",
	"offerings":    "tradition",
	"temple":       "tradition",
	"meditation":   "tradition",
	"yoga":         "tradition",

	"wedding": "wedding",

	"traditional attire": "traditional attire",
	"attire":             "traditional attire",
	"saree":              "traditional attire",
	"sari":               "traditional attire",
	"kurta":              "traditional attire",
	"jewelry":            "traditional attire",
	"jewellery":          "traditional attire",
	"dress":              "traditional attire",
	"outfit":             "traditional attire",
	"fashion":            "traditional attire",
	"formal":             "traditional attire",
	"formal wear":        "traditional attire",
	"casual":             "traditional attire",
	"turban":             "traditional attire",

	"indoor":   "indoor",
	"indoors":  "indoor",
	"interior": "indoor",
	"room":     "indoor",

	"home":         "home",
	"kitchen":      "home",
	"home setting": "home",
	"domestic setting": "home",
	"casual setting": "indoor",
	"window":       "indoor",

	"outdoor":  "outdoor",
	"outdoors": "outdoor",
	"outside":  "outdoor",
	"street":   "outdoor",

	"india":  "india",
	"indian": "india",

	"family":     "family",
	"couple":     "family",
	"child":      "family",
	"children":   "family",
	"kids":       "family",
	"young boy":  "family",
	"young girl": "family",
	"baby":       "family",

	"group":        "group",
	"crowd":        "group",
	"audience":     "group",
	"people":       "group",
	"woman":        "group",
	"women":        "group",
	"man":          "group",
	"men":          "group",
	"friends":      "group",
	"conversation": "group",

	"portrait": "portrait",

	"smile":     "smiles",
	"smiling":   "smiles",
	"joy":       "smiles",
	"joyful":    "smiles",
	"happy":     "smiles",
	"happiness": "smiles",

	"dance":        "performance",
	"dancing":      "performance",
	"performance":  "performance",
	"stage":        "performance",
	"microphone":   "performance",
	"speaker":      "performance",
	"speaking":     "performance",
	"speech":       "performance",
	"presentation": "performance",
	"music":        "performance",
	"singing":      "performance",

	"food":     "food",
	"meal":     "food",
	"dinner":   "food",
	"lunch":    "food",
	"cake":     "food",
	"sweets":   "food",
	"dessert":  "food",
	"thali":    "food",

	"decor":       "decor",
	"decoration":  "decor",
	"decorations": "decor",
	"garland":     "decor",
	"garlands":    "decor",
	"balloons":    "decor",
	"candle":      "decor",
	"candles":     "decor",
	"flowers":     "decor",
	"floral":      "decor",

	"meme":           "meme",
	"memes":          "meme",
	"comic":          "meme",
	"cartoon":        "meme",
	"screenshot":     "screenshot",
	"screen shot":    "screenshot",
	"screen capture": "screenshot",
	"receipt":        "receipt",
	"invoice":        "receipt",
	"document":       "document",
	"flyer":          "document",
	"whiteboard":     "document",
	"qr code":        "document",
}

// noisyAITags are generic camera/lighting filler terms that add clutter without meaning.
var noisyAITags = map[string]bool{
	"photo": true, "photograph": true, "photography": true, "photoshoot": true,
	"lighting": true, "indoor lighting": true, "daylight": true, "daytime": true,
	"colorful": true, "bright": true, "warm": true, "candid": true,
	"posing": true, "seated": true, "standing": true, "sitting": true,
	"individual": true, "person": true, "youth": true, "clapping": true,
	"waving": true, "interaction": true, "south asian": true,
	"background": true, "blurred": true, "evening": true,
	"setting": true, "moment": true, "scene": true, "view": true,
	"politics": true, "adult": true,
}

type tagSubstrRule struct {
	needle    string
	canonical string
}

var tagSubstrRules = []tagSubstrRule{
	{needle: "wedding", canonical: "wedding"},
	{needle: "marriage", canonical: "wedding"},
	{needle: "reception", canonical: "wedding"},
	{needle: "bride", canonical: "wedding"},
	{needle: "groom", canonical: "wedding"},
	{needle: "celebrat", canonical: "celebration"},
	{needle: "festiv", canonical: "celebration"},
	{needle: "attire", canonical: "traditional attire"},
	{needle: "clothing", canonical: "traditional attire"},
	{needle: "fashion", canonical: "traditional attire"},
	{needle: "makeup", canonical: "traditional attire"},
	{needle: "bindi", canonical: "traditional attire"},
	{needle: "saree", canonical: "traditional attire"},
	{needle: "kurta", canonical: "traditional attire"},
	{needle: "shirt", canonical: "traditional attire"},
	{needle: "ceremon", canonical: "tradition"},
	{needle: "tradition", canonical: "tradition"},
	{needle: "ritual", canonical: "tradition"},
	{needle: "relig", canonical: "tradition"},
	{needle: "spiritu", canonical: "tradition"},
	{needle: "cultur", canonical: "tradition"},
	{needle: "customs", canonical: "tradition"},
	{needle: "priest", canonical: "tradition"},
	{needle: "mehndi", canonical: "tradition"},
	{needle: "gather", canonical: "gathering"},
	{needle: "communit", canonical: "gathering"},
	{needle: "event", canonical: "gathering"},
	{needle: "social", canonical: "gathering"},
	{needle: "occasion", canonical: "gathering"},
	{needle: "function", canonical: "gathering"},
	{needle: "conference", canonical: "gathering"},
	{needle: "indoor", canonical: "indoor"},
	{needle: "interior", canonical: "indoor"},
	{needle: "outdoor", canonical: "outdoor"},
	{needle: "danc", canonical: "performance"},
	{needle: "speak", canonical: "performance"},
	{needle: "speech", canonical: "performance"},
	{needle: "perform", canonical: "performance"},
	{needle: "microphon", canonical: "performance"},
	{needle: "decor", canonical: "decor"},
	{needle: "garland", canonical: "decor"},
	{needle: "balloon", canonical: "decor"},
	{needle: "candle", canonical: "decor"},
	{needle: "cuisine", canonical: "food"},
	{needle: "cooking", canonical: "food"},
	{needle: "food", canonical: "food"},
	{needle: "smil", canonical: "smiles"},
	{needle: "joyful", canonical: "smiles"},
	{needle: "happy ", canonical: "smiles"},
	{needle: "family", canonical: "family"},
	{needle: "couple", canonical: "family"},
	{needle: "embrace", canonical: "family"},
	{needle: "hug", canonical: "family"},
	{needle: "group", canonical: "group"},
	{needle: "crowd", canonical: "group"},
	{needle: "woman", canonical: "group"},
	{needle: "women", canonical: "group"},
	{needle: "home setting", canonical: "home"},
}

const maxAITagsPerPhoto = 4

// CanonicalizeAITags clubs synonymous AI-generated tags into concise key tags,
// removes noisy filler words, and caps tags per photo to keep the library tidy.
func CanonicalizeAITags(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(raw))
	out := make([]string, 0, maxAITagsPerPhoto)

	for _, item := range raw {
		norm := strings.ToLower(strings.TrimSpace(item))
		if norm == "" {
			continue
		}
		// Keep explicit non-AI prefixes (like test or namespace tags) untouched.
		spaced := strings.Join(strings.Fields(nonAlphaSpaceRe.ReplaceAllString(norm, " ")), " ")
		if spaced == "" || noisyAITags[spaced] || noisyAITags[norm] {
			continue
		}

		canon := ""
		if mapped, ok := canonicalExactTags[norm]; ok {
			canon = mapped
		} else if mapped, ok := canonicalExactTags[spaced]; ok {
			canon = mapped
		} else {
			for _, rule := range tagSubstrRules {
				if strings.Contains(spaced, rule.needle) {
					canon = rule.canonical
					break
				}
			}
		}

		if canon == "" {
			// Preserve short 1-2 word standalone concepts (e.g. beach, sunset, travel);
			// drop verbose multi-word AI descriptions that don't match any key topic.
			if len(strings.Fields(spaced)) > 2 {
				continue
			}
			canon = norm
		}
		if noisyAITags[canon] {
			continue
		}
		if !seen[canon] {
			seen[canon] = true
			out = append(out, canon)
			if len(out) >= maxAITagsPerPhoto {
				break
			}
		}
	}
	return out
}

// ExtractTagsFromDescription derives up to maxAITagsPerPhoto canonical key tags
// from an AI scene description when structured JSON tags were omitted or truncated.
func ExtractTagsFromDescription(desc string) []string {
	lower := strings.ToLower(strings.TrimSpace(desc))
	if lower == "" {
		return nil
	}
	seen := make(map[string]bool, maxAITagsPerPhoto)
	out := make([]string, 0, maxAITagsPerPhoto)

	for _, rule := range tagSubstrRules {
		if strings.Contains(lower, rule.needle) && !seen[rule.canonical] {
			seen[rule.canonical] = true
			out = append(out, rule.canonical)
			if len(out) >= maxAITagsPerPhoto {
				return out
			}
		}
	}
	for _, kw := range []struct {
		needle    string
		canonical string
	}{
		{"portrait", "portrait"},
		{"india", "india"},
		{"beach", "beach"},
		{"sunset", "sunset"},
		{"mountain", "nature"},
		{"forest", "nature"},
		{"nature", "nature"},
		{"travel", "travel"},
		{"city", "city"},
		{"dog", "pet"},
		{"cat", "pet"},
	} {
		if strings.Contains(lower, kw.needle) && !seen[kw.canonical] {
			seen[kw.canonical] = true
			out = append(out, kw.canonical)
			if len(out) >= maxAITagsPerPhoto {
				return out
			}
		}
	}
	if len(out) == 0 {
		out = append(out, "general")
	}
	return out
}
