package recommendations

import (
	"context"
	"testing"
)

// AutoMix обоих типов на пустом движке возвращает пустую подборку без ошибки и
// без паники (недельный путь откатывается с обхода на пустой пул рекомендаций).
func TestAutoMixEmptyEngine(t *testing.T) {
	e := &Engine{}
	for _, kind := range []MixKind{MixDaily, MixWeekly} {
		got, err := e.AutoMix(context.Background(), kind, 10)
		if err != nil {
			t.Fatalf("%s: неожиданная ошибка %v", kind, err)
		}
		if len(got) != 0 {
			t.Fatalf("%s: ожидали пустую подборку, got %d", kind, len(got))
		}
	}
}
