package scheduler

import (
	"context"

	gencomp "github.com/ds454/competition-judge/src/generated/ds454/locomotive/competition/v0"
	"github.com/ds454/competition-judge/src/log"
	"github.com/ds454/competition-judge/src/model"
	"github.com/taskforcesh/bullmq-go"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// Scheduler is not horizontally scalable, so there will only ever be one instance.

/*
*

On start, scheduler needs to scan the database for competitions in the
NOT_STARTED and RUNNING state to place in the queue. It then needs to listen for
new competitions and competitions that move into the CANCELLED state.

Competitions that have not started need a timer to transition to
to the RUNNING state. We will place those competition ids into the queue
with the task TO_RUNNING.

Competitions that are running need a timer to transition to the
FINALIZING state. Competitions in this state are being judged by a worker container.
When finished, the worker will transition the competition to the FINISHED state.

To pass jobs to workers, we push them into a queue managed by BullMQ.

*
*/
func Start(ctx context.Context, queue *bullmq.Queue, dlq *bullmq.Queue, mongo *mongo.Database) {
}

func scheduleTransition(ctx context.Context, queue *bullmq.Queue, competitionId string, newState gencomp.CompetitionState) error {
	newStateAsString, err := model.CompStateToString(newState)
	if err != nil {
		log.Error("Problem converting new state to ")
		return err
	}
	job, err := queue.Add(ctx)
}

func makeUniqueJobId(competitionJobId string, newState string) string {
	return competitionJobId + "->" + newState
}
