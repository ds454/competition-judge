package judge

import (
	"context"

	"github.com/ds454/competition-judge/src/log"
	"github.com/taskforcesh/bullmq-go"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

func Start(ctx context.Context, queue *bullmq.Queue, collection *mongo.Collection) {
	log.Info("Starting judge loop")

	log.Info("Exiting judge main loop")
}
