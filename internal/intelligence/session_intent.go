package intelligence

import (
	"fmt"
	"unicode/utf8"
)

func ValidateSessionIntent(input PlanningInput, intent SessionIntent) error {
	if intent.Transition != "smooth" && intent.Transition != "contrast" {
		return fmt.Errorf("unknown transition policy")
	}
	if !unit(intent.Novelty) || !unit(intent.Closeness) || utf8.RuneCountInString(intent.Direction) > 120 || len(intent.Interests) > 6 || len(intent.Energy) > 12 {
		return fmt.Errorf("invalid session intent")
	}
	known := map[string]bool{}
	for _, interest := range input.Taste.Interests {
		known[interest.ID] = true
	}
	seen := map[string]bool{}
	for _, interest := range intent.Interests {
		if !known[interest.ID] || seen[interest.ID] || !unit(interest.Weight) {
			return fmt.Errorf("unknown or invalid interest")
		}
		seen[interest.ID] = true
	}
	for _, energy := range intent.Energy {
		if !unit(energy) {
			return fmt.Errorf("invalid energy target")
		}
	}
	if input.Session.Mode == RadioTrack && intent.Closeness < .7 {
		return fmt.Errorf("track radio requires seed adherence")
	}
	return nil
}

func LocalSessionIntent(input PlanningInput, strategy Strategy) *SessionIntent {
	intent := &SessionIntent{Direction: "context", Transition: "smooth", Novelty: strategy.Exploration, Closeness: strategy.SeedAdherence, Interests: []InterestWeight{}, Energy: []float64{}}
	if input.Session.Mode == RadioTrack {
		intent.Closeness = max(.7, intent.Closeness)
	}
	for _, interest := range input.Taste.Interests {
		intent.Interests = append(intent.Interests, InterestWeight{ID: interest.ID, Weight: interest.Weight})
	}
	return intent
}
