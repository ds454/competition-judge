package worker

import (
	"testing"

	"github.com/ds454/competition-judge/src/model"
	"github.com/taskforcesh/bullmq-go"
)

func TestIsLastAttempt(t *testing.T) {
	three := int64(3)
	cases := []struct {
		opts *bullmq.JobOptions
		made int64
		want bool
	}{
		{&bullmq.JobOptions{Attempts: &three}, 0, false},
		{&bullmq.JobOptions{Attempts: &three}, 1, false},
		{&bullmq.JobOptions{Attempts: &three}, 2, true},
		{&bullmq.JobOptions{}, 0, true},
		{nil, 0, true},
	}
	for _, c := range cases {
		job := &bullmq.Job{Opts: c.opts, AttemptsMade: c.made}
		if got := isLastAttempt(job); got != c.want {
			t.Errorf("opts %+v, %d made: got %v, want %v", c.opts, c.made, got, c.want)
		}
	}
}

func TestStoredUserProgress(t *testing.T) {
	at := int64(100)
	alice := model.User{UUID: "alice", SteamID: "1"}
	bob := model.User{UUID: "bob", SteamID: "2"}
	competition := model.Competition{
		WinConditions: []model.GameAchievement{{AchievementID: "a"}, {AchievementID: "b"}},
		Snapshot: model.ProgressSnapshot{Timestamp: 50, Progress: []model.UserProgress{
			model.NewUserProgress(alice, []model.UserAchievement{
				{AchievementID: "a", Completed: true, CompletionTime: &at},
				{AchievementID: "b"},
			}),
		}},
	}

	stored := storedUserProgress(competition, alice)
	if stored.CompletionPercent != 0.5 || stored.MostRecentAchievementCompletionTime != 100 {
		t.Errorf("alice should keep her stored progress, got %+v", stored)
	}

	missing := storedUserProgress(competition, bob)
	if missing.CompletionPercent != 0 || len(missing.Progress) != 2 || missing.User.UUID != "bob" {
		t.Errorf("bob isn't stored, so he should have no progress on every win condition, got %+v", missing)
	}
}
