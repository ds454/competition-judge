package main

import (
	"context"
	"os"
	"strconv"
	"time"

	"github.com/ds454/competition-judge/src/config"
	"github.com/ds454/competition-judge/src/judge"
	"github.com/ds454/competition-judge/src/log"
	"github.com/ds454/competition-judge/src/scheduler"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"

	bullmq "github.com/taskforcesh/bullmq-go"
	"github.com/taskforcesh/bullmq-go/redisbackend"
)

const (
	schedulerMode = "SCHEDULER"
	judgeMode     = "JUDGE"
)

func main() {
	log.Debug("Loading config...")
	config := config.GetConfig()
	log.Debug("Done")

	switch config.Mode {
	case schedulerMode:

	case judgeMode:

	default:
		log.Error("Invalid mode %s, must be either %s or %s", config.Mode, schedulerMode, judgeMode)
		os.Exit(1)
	}

	log.Info("%s", "Starting in mode: "+config.Mode)

	log.Info("Initializing BullMQ...")
	log.Info("%s", "Connecting to redis on "+config.RedisHost+":"+config.RedisPort+":"+strconv.Itoa(config.RedisDB))
	redisQueueBackend := redisbackend.New(redisbackend.Options{
		Addr:     config.RedisHost + ":" + config.RedisPort,
		Password: config.RedisPassword,
		DB:       config.RedisDB,
	})
	queue, err := bullmq.NewQueue(config.QueueName, &bullmq.QueueOptions{Backend: redisQueueBackend})
	dlq, err := bullmq.NewQueue(config.QueueName+"dlq", &bullmq.QueueOptions{Backend: redisQueueBackend})
	if err != nil {
		log.Error("Unable to initialize or connect to queue:")
		log.Abort("%v", err)
	}
	defer queue.Close()
	log.Info("Done")

	mongoUri := "mongodb://" + config.MongoHost + ":" + config.MongoPort
	log.Info("Connecting to MongoDB at %s (replica set %s)...", mongoUri, config.MongoReplicaSet)
	log.Debug("Building mongo client...")
	mongoOptions := options.Client().ApplyURI(mongoUri).SetReplicaSet(config.MongoReplicaSet).SetAuth(options.Credential{
		Username:   config.MongoUsername,
		Password:   config.MongoPassword,
		AuthSource: "admin",
	})
	mongoClient, err := mongo.Connect(mongoOptions)
	if err != nil {
		log.Error("Unable to create MongoDB client:")
		log.Abort("%v", err)
	}
	defer mongoClient.Disconnect(context.Background())
	log.Debug("Done")
	log.Debug("Pinging mongo...")
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(config.MongoPingTimeout)*time.Second)
	defer cancel()
	if err := mongoClient.Ping(ctx, readpref.Primary()); err != nil {
		log.Error("Unable to reach MongoDB:")
		log.Abort("%v", err)
	}
	db := mongoClient.Database(config.MongoDB)
	log.Info("Done")

	switch config.Mode {
	case schedulerMode:
		scheduler.Start(context.Background(), queue, dlq, db)
		break

	case judgeMode:
		judge.Start(context.Background(), queue, db)
		break
	}

	log.Info("Goodbye!")
}
