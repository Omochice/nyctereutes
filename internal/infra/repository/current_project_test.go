package repository

import (
	"context"
	"errors"
	"testing"

	"github.com/Omochice/nyctereutes/internal/glab"
)

func TestCurrentProjectPathErrorsWhenTheResponseCarriesNoPath(t *testing.T) {
	runner := glab.RunnerFunc(func(context.Context, ...string) ([]byte, error) {
		return []byte(`{}`), nil
	})
	if _, err := NewClient(runner).CurrentProjectPath(context.Background()); !errors.Is(err, errProjectPathMissing) {
		t.Errorf("error = %v, want it to wrap errProjectPathMissing", err)
	}
}
