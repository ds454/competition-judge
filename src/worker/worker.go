package worker

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/ds454/competition-judge/src/config"
	gencomp "github.com/ds454/competition-judge/src/generated/ds454/locomotive/competition/v0"
	genproblem "github.com/ds454/competition-judge/src/generated/ds454/locomotive/problem/v0"
	gensteam "github.com/ds454/competition-judge/src/generated/ds454/locomotive/steam_service/v0"
	"github.com/ds454/competition-judge/src/log"
	"github.com/ds454/competition-judge/src/model"
	"github.com/taskforcesh/bullmq-go"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"golang.org/x/sync/errgroup"
)

// How long jobs in flight get to finish after SIGTERM/SIGINT before they're
// cancelled. Under kubernetes' default 30s termination grace period.
const shutdownGracePeriod = 25 * time.Second

// Processes transition jobs from the queue, WORKER_MAX_CONCURRENCY at a time,
// until SIGTERM/SIGINT or ctx is cancelled. Exits the process if the worker
// can't run.
func Start(ctx context.Context, backend bullmq.BackendFactory, queueName string, dlq *bullmq.Queue, collection *mongo.Collection) {
	concurrency := config.GetConfig().MaxConcurrency
	log.Info("Starting worker loop on queue %s with concurrency %d", queueName, concurrency)

	// Shows up on the jobs it processes and on its redis connection
	name, err := os.Hostname()
	if err != nil {
		name = "competition-judge-worker"
	}

	processor := func(jobCtx context.Context, job *bullmq.Job) (any, error) {
		var rawId string
		if err := job.DecodeData(&rawId); err != nil {
			log.Error("Job %s has data that isn't a competition id: %v", job.ID, err)
			return nil, bullmq.NewUnrecoverableError("job data is not a competition id: %v", err)
		}
		competitionId, err := model.ParseUUID(rawId)
		if err != nil {
			log.Error("Job %s has competition id %q, which isn't a uuid", job.ID, rawId)
			return nil, bullmq.NewUnrecoverableError("%v", err)
		}

		// The job name is the state we're transitioning the competition to
		log.Debug("Processing job %s (attempt %d): competition %s to %s", job.ID, job.AttemptsMade+1, competitionId, job.Name)
		result := processJob(jobCtx, collection, dlq, competitionId, job.Name, isLastAttempt(job))
		log.Debug("Job %s finished with %s", job.ID, result)

		switch result {
		case JobSuccess:
			return nil, nil
		case JobRerun:
			return nil, fmt.Errorf("transitioning competition %s to %s failed, will be retried", competitionId, job.Name)
		default:
			return nil, bullmq.NewUnrecoverableError("transitioning competition %s to %s failed, won't be retried", competitionId, job.Name)
		}
	}

	worker, err := bullmq.NewWorker(queueName, processor, &bullmq.WorkerOptions{
		Backend:     backend,
		Name:        name,
		Concurrency: concurrency,
	})
	if err != nil {
		log.Error("Unable to create queue worker:")
		log.Abort("%v", err)
	}

	// On a signal, stop taking jobs and give the ones running a grace period
	// to finish. Jobs still running after it are cancelled, and come back from
	// the stalled check once their lock expires, without using an attempt.
	sigCtx, stopSignals := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	runCtx, cancelRun := context.WithCancel(context.Background())
	defer cancelRun()

	go func() {
		<-sigCtx.Done()
		log.Info("Shutting down, waiting up to %s for running jobs", shutdownGracePeriod)
		timer := time.AfterFunc(shutdownGracePeriod, cancelRun)
		defer timer.Stop()
		_ = worker.Close()
	}()

	runErr := worker.Run(runCtx)
	// Close may be called again: it waits for the call above to finish
	if err := worker.Close(); err != nil {
		log.Error("Problem closing queue worker: %v", err)
	}

	switch {
	case runErr == nil:
		log.Info("Worker loop stopped")
	case errors.Is(runErr, context.Canceled):
		log.Warn("Grace period ran out, jobs still running were left for the stalled check")
	default:
		log.Error("Worker loop stopped unexpectedly:")
		log.Abort("%v", runErr)
	}
}

// What processJob wants done with the job it ran
type JobResult int

const (
	// The transition is done. The job completes.
	JobSuccess JobResult = iota

	// Something we can wait out went wrong (mongo or steam service unreachable,
	// steam down). The job is retried using its attempts and backoff.
	JobRerun

	// Running the job again won't help, e.g. the competition already moved on
	// or was cancelled, or the transition doesn't exist. The job fails without
	// using its remaining attempts.
	JobNoRerun
)

func (r JobResult) String() string {
	switch r {
	case JobSuccess:
		return "SUCCESS"
	case JobRerun:
		return "RERUN"
	case JobNoRerun:
		return "NO_RERUN"
	}
	return fmt.Sprintf("JobResult(%d)", int(r))
}

// True if a failure now won't be retried. BullMQ makes one attempt when the
// job has no attempts set.
func isLastAttempt(job *bullmq.Job) bool {
	attempts := int64(1)
	if job.Opts != nil && job.Opts.Attempts != nil {
		attempts = *job.Opts.Attempts
	}
	return job.AttemptsMade+1 >= attempts
}

// lastAttempt says whether this is the job's last attempt. On it, users steam
// still can't be reached for keep their stored progress, so the competition
// finishes instead of staying FINALIZING forever.
func processJob(ctx context.Context, collection *mongo.Collection, dlq *bullmq.Queue, competitionId model.UUID, nextState string, lastAttempt bool) JobResult {

	switch nextState {
	case "RUNNING":
		newState, result, err := transitionCompetitionToRunning(ctx, collection, competitionId)
		if err != nil {
			log.Error("Unable to transition competition %s to RUNNING:", competitionId)
			log.Error("%v", err)
			return JobRerun
		}
		if !result {
			log.Warn("Someone else has alread processed this job for competition %s. There may be a race condition somewhere around here.", competitionId)
			return JobNoRerun
		}

		// Not enough people accepted their invitations. The job still did its
		// work. The FINALIZING job left in the queue does nothing, since the
		// competition isn't RUNNING.
		if newState == gencomp.CompetitionState_CANCELLED {
			log.Info("Competition %s didn't have enough competitors to start, cancelled it", competitionId)
		}

	case "FINALIZING":
		result, err := transitionCompetitionToFinalizing(ctx, collection, competitionId)
		if err != nil {
			log.Error("Unable to transition competition %s to FINALIZING:", competitionId)
			log.Error("%v", err)
			return JobRerun
		}
		if !result {
			log.Warn("Someone else has alread processed this job for competition %s. There may be a race condition somewhere around here.", competitionId)
			return JobNoRerun
		}

		// Get the snapshot
		snapshot, err := getFinalCompetitionSnapshot(ctx, collection, competitionId, lastAttempt)
		if err != nil {
			log.Error("Unable to get competition %s results from steam service:", competitionId)
			log.Error("%v", err)
			return JobRerun
		}

		// Apply it to the competition and transition it to FINISHED.
		// If we wanted to get really crazy we could cache the results in redis if it fails so the next guy doesn't have to go all the way to steam.
		success, err := finishCompetition(ctx, collection, competitionId, snapshot)
		if err != nil {
			log.Error("Unable to apply snapshot to competition %s:", competitionId)
			log.Error("%v", err)
			return JobRerun
		}
		if !success {
			log.Warn("Someone else got results for competition %s before we did", competitionId)
		}

	default:
		log.Warn("Receive request to transition competition %s to state %s, which is currently not possible", competitionId, nextState)
		if _, err := dlq.Add(ctx, "comp_unimpl_transition:"+competitionId.String()+":"+nextState, "impossible", &bullmq.JobOptions{}); err != nil {
			log.Error("Unable to add to dead letter queue")
		}
		return JobNoRerun
	}

	return JobSuccess
}

// At least this many competitors are needed to start a competition. The
// competition service makes the host invite at least one other person.
const minimumCompetitors = 2

const notEnoughCompetitorsReason = "Nobody accepted the invitation"

// Starts the competition if enough people accepted their invitations, and
// cancels it otherwise. Pending invitations are cleared either way.
//
// The count and the state change happen in one atomic update, so an invitation
// accepted at the last moment is either counted, or fails because the
// competition service only accepts invitations while it's NOT_STARTED.
//
// Returns the state the competition ended up in, and false if it wasn't
// NOT_STARTED.
func transitionCompetitionToRunning(ctx context.Context, collection *mongo.Collection, competitionId model.UUID) (gencomp.CompetitionState, bool, error) {
	enough := bson.D{{Key: "$gte", Value: bson.A{
		bson.D{{Key: "$size", Value: "$competitors"}},
		minimumCompetitors,
	}}}

	var result model.CompetitionSchedule
	err := collection.FindOneAndUpdate(
		ctx,
		bson.D{
			{Key: "_id", Value: competitionId},
			{Key: "state", Value: "NOT_STARTED"},
		},
		// An update pipeline, so the competitor count is read on the server
		mongo.Pipeline{{{Key: "$set", Value: bson.D{
			{Key: "state", Value: bson.D{{Key: "$cond", Value: bson.A{enough, "RUNNING", "CANCELLED"}}}},
			// $$REMOVE leaves the field out, like the competition service does when it isn't cancelled
			{Key: "cancellationReason", Value: bson.D{{Key: "$cond", Value: bson.A{enough, "$$REMOVE", notEnoughCompetitorsReason}}}},
			{Key: "invitations", Value: bson.A{}},
		}}}},
		options.FindOneAndUpdate().
			SetReturnDocument(options.After).
			SetProjection(model.CompetitionScheduleProjection),
	).Decode(&result)

	if errors.Is(err, mongo.ErrNoDocuments) {
		return 0, false, nil
	}
	if err != nil {
		log.Error("Problem transitioning competition %s from NOT_STARTED:", competitionId)
		log.Error("%v", err)
		return 0, false, err
	}

	return result.State, true, nil
}

func transitionCompetitionToFinalizing(ctx context.Context, collection *mongo.Collection, competitionId model.UUID) (bool, error) {

	result, err := collection.UpdateOne(
		ctx,
		bson.D{
			{Key: "_id", Value: competitionId},
			// Already FINALIZING when a previous attempt couldn't reach steam
			{Key: "state", Value: bson.D{{Key: "$in", Value: bson.A{"RUNNING", "FINALIZING"}}}},
		},
		bson.D{{Key: "$set", Value: bson.D{
			{Key: "state", Value: "FINALIZING"},
		}}},
	)

	if err != nil {
		log.Error("Problem transitioning competition %s to FINALIZING:", competitionId)
		log.Error("%v", err)
		return false, err
	}

	return (result.MatchedCount == 1), nil
}

func finishCompetition(ctx context.Context, collection *mongo.Collection, competitionId model.UUID, snapshot model.ProgressSnapshot) (bool, error) {

	result, err := collection.UpdateOne(
		ctx,
		bson.D{
			{Key: "_id", Value: competitionId},
			{Key: "state", Value: "FINALIZING"},
		},
		bson.D{{Key: "$set", Value: bson.D{
			{Key: "state", Value: "FINISHED"},
			{Key: "snapshot", Value: snapshot},
		}}},
	)

	if err != nil {
		log.Error("Problem finishing competition %s:", competitionId)
		log.Error("%v", err)
		return false, err
	}

	return result.MatchedCount == 1, nil
}

// Since it's all glue code, everything below here is Generated by Claude

// Builds the final, ranked results of a competition from steam. The same thing
// the competition service does when it refreshes progress
// (CompetitionProgressRefresher.getCompetitionProgressSnapshot).
//
// A user whose steam account can't be read (private, doesn't exist) counts as
// having no progress. Steam service reports those the same as an outage when
// loading achievements, so the account is looked up to tell them apart.
//
// Steam service or steam itself being unreachable for a user fails the whole
// snapshot, so the job is retried and the competition stays FINALIZING instead
// of finishing with progress missing. On the last
// attempt those users keep the progress in the stored snapshot instead, so a
// steam outage never overwrites progress and the competition still finishes.
// If no user could be reached the stored snapshot is kept as it is, timestamp
// included.
func getFinalCompetitionSnapshot(ctx context.Context, collection *mongo.Collection, competitionId model.UUID, lastAttempt bool) (model.ProgressSnapshot, error) {

	// Load the full competition from mongo. The stored snapshot is the fallback
	// for users steam can't be reached for.
	var competition model.Competition
	err := collection.FindOne(ctx, bson.D{{Key: "_id", Value: competitionId}}).Decode(&competition)
	if err != nil {
		return model.ProgressSnapshot{}, fmt.Errorf("unable to load competition %s: %w", competitionId, err)
	}

	// The game id was checked to be a steam app id when the competition was made
	appId, err := strconv.ParseInt(competition.GameID, 10, 64)
	if err != nil {
		return model.ProgressSnapshot{}, fmt.Errorf("competition %s has game id %q, which is not a steam app id", competitionId, competition.GameID)
	}

	timeout := time.Duration(config.GetConfig().SteamServiceTimeoutSeconds) * time.Second
	steam := getSteamClient()

	// Ask steam about every competitor in parallel. Every call runs to the end,
	// since on the last attempt the users that did answer are still used.
	responses := make([]*gensteam.GetUserAchievementsForGameAppIdResponse, len(competition.Competitors))
	callErrors := make([]error, len(competition.Competitors))
	var group errgroup.Group
	for i, user := range competition.Competitors {
		group.Go(func() error {
			callCtx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()

			response, err := steam.GetUserAchievementsForGameAppId(callCtx, &gensteam.GetUserAchievementsForGameAppIdRequest{
				AppId:   appId,
				SteamId: user.SteamID,
			})
			if err != nil {
				callErrors[i] = fmt.Errorf("unable to load achievement progress for user %s from steam service: %w", user.UUID, err)
			} else {
				responses[i] = response
			}
			return nil
		})
	}
	_ = group.Wait()

	// Build each user's progress
	usersProgress := make([]model.UserProgress, len(competition.Competitors))
	failed := []int{}
	for i, user := range competition.Competitors {
		if callErrors[i] == nil {
			// Only fails when steam service couldn't reach steam
			usersProgress[i], callErrors[i] = buildUserProgress(competition, user, responses[i])
		}
		if callErrors[i] != nil {
			failed = append(failed, i)
		}
	}

	// Steam service can't tell an outage from a private or deleted account when
	// loading achievements, so ask about the account. A private or deleted one
	// gets no progress, since steam answered and so isn't down.
	accountProblems := unreadableAccountProblems(ctx, steam, timeout, competition, failed)

	// Then rank them
	unreachable := 0
	for _, i := range failed {
		user := competition.Competitors[i]
		if problem := accountProblems[i]; problem != nil {
			usersProgress[i], _ = buildUserProgress(competition, user, &gensteam.GetUserAchievementsForGameAppIdResponse{
				Result: &gensteam.GetUserAchievementsForGameAppIdResponse_Problem{Problem: problem},
			})
			continue
		}

		err := callErrors[i]
		if !lastAttempt {
			return model.ProgressSnapshot{}, err
		}

		log.Warn("Last attempt for competition %s and steam still can't be reached for user %s, keeping their stored progress: %v",
			competitionId, user.UUID, err)
		usersProgress[i] = storedUserProgress(competition, user)
		unreachable++
	}

	// Nothing new came from steam, so the stored snapshot is still the latest
	timestamp := time.Now().Unix()
	if unreachable == len(competition.Competitors) {
		timestamp = competition.Snapshot.Timestamp
	}

	snapshot, err := model.NewProgressSnapshot(timestamp, usersProgress)
	if err != nil {
		return model.ProgressSnapshot{}, fmt.Errorf("unable to rank competition %s: %w", competitionId, err)
	}

	log.Debug("Built final snapshot for competition %s", competitionId)
	return snapshot, nil
}

// Looks up the steam account of each competitor at the given indexes, in
// parallel. Returns, by competitor index, the problem for each account that's
// private or doesn't exist. An account that's fine or couldn't be looked up
// isn't in it.
func unreadableAccountProblems(ctx context.Context, steam gensteam.SteamServiceClient, timeout time.Duration,
	competition model.Competition, indexes []int) map[int]*genproblem.Problem {

	problems := make([]*genproblem.Problem, len(competition.Competitors))
	var group errgroup.Group
	for _, i := range indexes {
		user := competition.Competitors[i]
		group.Go(func() error {
			callCtx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()

			response, err := steam.GetUserInformationFromSteamId(callCtx, &gensteam.GetUserInformationFromSteamIdRequest{SteamId: user.SteamID})
			if err != nil {
				log.Warn("Unable to look up the steam account of user %s in competition %s: %v", user.UUID, competition.ID, err)
				return nil
			}
			problem := response.GetProblem()
			if problem != nil && (problem.GetProblem() == genproblem.ProblemType_SteamAccountIsPrivate ||
				problem.GetProblem() == genproblem.ProblemType_InvalidSteamID) {
				problems[i] = problem
			}
			return nil
		})
	}
	_ = group.Wait()

	found := map[int]*genproblem.Problem{}
	for i, problem := range problems {
		if problem != nil {
			found[i] = problem
		}
	}
	return found
}

// A user's progress as the stored snapshot has it, from the last refresh while
// the competition was running. A user it doesn't have gets no progress, like
// the snapshot a new competition starts with.
func storedUserProgress(competition model.Competition, user model.User) model.UserProgress {
	for _, stored := range competition.Snapshot.Progress {
		if stored.User.UUID == user.UUID {
			return model.NewUserProgress(user, stored.Progress)
		}
	}

	progress := make([]model.UserAchievement, 0, len(competition.WinConditions))
	for _, winCondition := range competition.WinConditions {
		progress = append(progress, model.UserAchievement{AchievementID: winCondition.AchievementID})
	}
	return model.NewUserProgress(user, progress)
}
