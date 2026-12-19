package intelligence

import "testing"

func TestSessionIntentValidationAndFallback(t *testing.T) {
	input := PlanningInput{Taste: TasteProfile{Interests: []TasteDirection{{ID: "jazz", Weight: .4}}}, Session: SessionProfile{Mode: RadioTrack}}
	intent := LocalSessionIntent(input, Strategy{Exploration: .2, SeedAdherence: .4})
	if err := ValidateSessionIntent(input, *intent); err != nil {
		t.Fatal(err)
	}
	invalid := *intent
	invalid.Closeness = .1
	if ValidateSessionIntent(input, invalid) == nil {
		t.Fatal("accepted loose seed adherence")
	}
	invalid = *intent
	invalid.Interests = []InterestWeight{{ID: "invented", Weight: .5}}
	if ValidateSessionIntent(input, invalid) == nil {
		t.Fatal("accepted invented direction")
	}
	invalid = *intent
	invalid.Energy = []float64{2}
	if ValidateSessionIntent(input, invalid) == nil {
		t.Fatal("accepted out-of-range energy")
	}
}
