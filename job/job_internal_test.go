package job

import (
	"testing"
	"time"
)

func TestNilJobMethods(t *testing.T) {
	var j *job

	if j.IsFire(time.Now()) {
		t.Fatal("nil job must not fire")
	}
	if !j.Next(time.Now()).IsZero() {
		t.Fatal("nil job must not return a next time")
	}
	if j.Count() != 0 || j.Name() != "" || j.Schedule() != "" {
		t.Fatal("nil job returned non-zero values")
	}
	if err := j.Run(); err != nil {
		t.Fatalf("nil job Run: %v", err)
	}
	j.Wait()
	_ = j.Info()
}
