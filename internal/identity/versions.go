package identity

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"strings"

	"Cryon2/internal/domain"
)

var versionSuffix = regexp.MustCompile(`(?i)\s*[\(\[]([^\)\]]+)[\)\]]\s*$`)
var versionWords = regexp.MustCompile(`(?i)^(original( mix| version)?|uncensored( version)?|explicit( version)?|clean( edit| version)?|censored( edit| version)?|radio edit|live(?: .*)?|remix(?: .*)?|.* remix|acoustic(?: .*)?|remaster(?:ed)?(?: .*)?|instrumental|sped up|slowed(?: .*)?|cover(?: .*)?|edit|extended(?: mix| version)?)$`)

// DescribeVersion prefers explicit source metadata. Only a recognized version
// suffix supplies title evidence; an unmarked title remains Unknown.
func DescribeVersion(t domain.Track) domain.VersionInfo {
	v := t.VersionInfo
	if v.Kind == "" {
		v.Kind = domain.VersionUnknown
	}
	if v.ContentRating == "" {
		v.ContentRating = domain.ContentUnknown
	}
	if v.Kind == domain.VersionExplicit {
		v.Kind = domain.VersionUnknown
		v.ContentRating = domain.ContentExplicit
	}
	if v.Source == "" {
		v.Source = t.Service
	}
	suffix := versionSuffix.FindStringSubmatch(t.Title)
	if len(suffix) < 2 || !versionWords.MatchString(strings.TrimSpace(suffix[1])) {
		return v
	}
	word := strings.ToLower(strings.TrimSpace(suffix[1]))
	kind := domain.VersionUnknown
	rating := domain.ContentUnknown
	switch {
	case strings.HasPrefix(word, "original"):
		kind = domain.VersionOriginal
	case strings.HasPrefix(word, "uncensored"):
		kind = domain.VersionUncensored
	case strings.HasPrefix(word, "explicit"):
		rating = domain.ContentExplicit
	case strings.HasPrefix(word, "clean"):
		kind = domain.VersionClean
		rating = domain.ContentClean
	case strings.HasPrefix(word, "censored"):
		kind = domain.VersionCensored
	case word == "radio edit":
		kind = domain.VersionRadioEdit
	case strings.Contains(word, "remix"):
		kind = domain.VersionRemix
	case strings.HasPrefix(word, "live"):
		kind = domain.VersionLive
	case strings.HasPrefix(word, "acoustic"):
		kind = domain.VersionAcoustic
	case strings.HasPrefix(word, "remaster"):
		kind = domain.VersionRemaster
	case strings.HasPrefix(word, "cover"):
		kind = domain.VersionCover
	case word == "instrumental":
		kind = domain.VersionInstrumental
	case word == "sped up":
		kind = domain.VersionSpedUp
	case strings.HasPrefix(word, "slowed"):
		kind = domain.VersionSlowed
	default:
		kind = domain.VersionOther
	}
	if v.Kind == domain.VersionUnknown && kind != domain.VersionUnknown {
		v.Kind = kind
		v.Confidence = .8
		v.Evidence = "version_suffix"
	}
	if v.ContentRating == domain.ContentUnknown && rating != domain.ContentUnknown {
		v.ContentRating = rating
		v.Confidence = max(v.Confidence, .8)
		v.Evidence = "version_suffix"
	}
	return v
}
func workTitle(title string) string {
	for {
		parts := versionSuffix.FindStringSubmatchIndex(title)
		if len(parts) < 4 || !versionWords.MatchString(strings.TrimSpace(title[parts[2]:parts[3]])) {
			break
		}
		title = strings.TrimSpace(title[:parts[0]])
	}
	words := strings.Fields(title)
	for start := 1; start < len(words); start++ {
		suffix := strings.Join(words[start:], " ")
		for _, word := range strings.Fields(strings.ToLower(suffix)) {
			if word == "remix" {
				title = strings.Join(words[:start], " ")
				start = len(words)
				break
			}
		}
	}
	return recordingTitle(title)
}
func WorkID(t domain.Track) string {
	h := sha256.Sum256([]byte(artistName(firstArtist(t)) + "|" + workTitle(t.Title)))
	return fmt.Sprintf("work_%x", h[:12])
}

func versionCompatible(a, b domain.Track) bool {
	x, y := DescribeVersion(a), DescribeVersion(b)
	if x.ContentRating != domain.ContentUnknown && y.ContentRating != domain.ContentUnknown && x.ContentRating != y.ContentRating {
		return false
	}
	if x.Kind != y.Kind && (x.Kind != domain.VersionUnknown || y.Kind != domain.VersionUnknown) {
		// A confirmed original can match an unmarked copy; edited recordings
		// require equivalent version metadata rather than absence of a label.
		if !((x.Kind == domain.VersionOriginal && y.Kind == domain.VersionUnknown) || (y.Kind == domain.VersionOriginal && x.Kind == domain.VersionUnknown)) {
			return false
		}
	}
	return true
}

// AlternativeRecording links versions of a work without asserting identical
// phonograms or replacing their ISRCs. Only an identified version difference
// permits automatic alternative selection; two unknown namesakes stay separate.
func AlternativeRecording(a, b domain.Track) bool {
	x, y := DescribeVersion(a), DescribeVersion(b)
	if x.Kind == y.Kind && (x.ContentRating == y.ContentRating || x.ContentRating == domain.ContentUnknown || y.ContentRating == domain.ContentUnknown) {
		return false
	}
	if workTitle(a.Title) == "" || workTitle(a.Title) != workTitle(b.Title) {
		return false
	}
	match := false
	for _, l := range a.Artists {
		for _, r := range b.Artists {
			if artistName(l) != "" && artistName(l) == artistName(r) {
				match = true
			}
		}
	}
	return match
}

// EditAlternative permits work-level resolution between identified studio
// edits only. A live/remix/remaster is a different performance/master and
// cannot silently replace the requested recording.
func EditAlternative(a, b domain.Track) bool {
	allowed := func(k domain.VersionKind) bool {
		switch k {
		case domain.VersionOriginal, domain.VersionUnknown, domain.VersionClean, domain.VersionCensored, domain.VersionRadioEdit, domain.VersionUncensored:
			return true
		}
		return false
	}
	if !allowed(DescribeVersion(a).Kind) || !allowed(DescribeVersion(b).Kind) || !AlternativeRecording(a, b) {
		return false
	}
	if a.DurationMs > 0 && b.DurationMs > 0 {
		delta := a.DurationMs - b.DurationMs
		if delta < 0 {
			delta = -delta
		}
		if delta > max(30000, a.DurationMs/5) {
			return false
		}
	}
	return true
}

type VersionPreferences struct {
	PreferOriginal     bool   `json:"preferOriginal"`
	ExplicitPolicy     string `json:"explicitPolicy"`
	AllowRadioEdits    bool   `json:"allowRadioEdits"`
	AllowLive          bool   `json:"allowLive"`
	AllowRemix         bool   `json:"allowRemix"`
	AllowOtherVariants bool   `json:"allowOtherVariants"`
}

func DefaultVersionPreferences() VersionPreferences {
	return VersionPreferences{true, "allow", false, true, true, true}
}
func VersionAllowed(t domain.Track, p VersionPreferences) bool {
	v := DescribeVersion(t)
	if p.ExplicitPolicy == "avoid" && v.ContentRating == domain.ContentExplicit {
		return false
	}
	if p.ExplicitPolicy == "only" && v.ContentRating != domain.ContentExplicit {
		return false
	}
	switch v.Kind {
	case domain.VersionRadioEdit:
		return p.AllowRadioEdits
	case domain.VersionLive:
		return p.AllowLive
	case domain.VersionRemix:
		return p.AllowRemix
	case domain.VersionAcoustic, domain.VersionRemaster, domain.VersionInstrumental, domain.VersionSpedUp, domain.VersionSlowed, domain.VersionCover, domain.VersionOther:
		return p.AllowOtherVariants
	}
	return true
}
func VersionPriority(t domain.Track, p VersionPreferences) int {
	if !p.PreferOriginal {
		return 0
	}
	v := DescribeVersion(t)
	switch v.Kind {
	case domain.VersionOriginal, domain.VersionUncensored:
		return 3
	case domain.VersionUnknown:
		if v.ContentRating == domain.ContentClean {
			return 0
		}
		return 2
	case domain.VersionClean, domain.VersionCensored, domain.VersionRadioEdit:
		return 0
	default:
		return 1
	}
}
func VersionSelectionReason(t domain.Track) string {
	v := DescribeVersion(t)
	switch v.Kind {
	case domain.VersionOriginal:
		return "Пометка Original в метаданных источника"
	case domain.VersionUncensored:
		return "Версия с явной пометкой Uncensored"
	case domain.VersionUnknown:
		return "Тип версии не установлен; оригинальность не подтверждена"
	default:
		return "Доступная альтернативная версия: " + string(v.Kind)
	}
}
