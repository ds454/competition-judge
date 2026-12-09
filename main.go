package main

import (
	"context"
	"os"
	"strconv"
	"time"

	"github.com/ds454/competition-judge/src/config"
	"github.com/ds454/competition-judge/src/log"
	"github.com/ds454/competition-judge/src/model"
	"github.com/ds454/competition-judge/src/scheduler"
	"github.com/ds454/competition-judge/src/worker"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"

	bullmq "github.com/taskforcesh/bullmq-go"
	"github.com/taskforcesh/bullmq-go/redisbackend"
)

const (
	schedulerMode = "SCHEDULER"
	judgeMode     = "WORKER"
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
	if err != nil {
		log.Error("Unable to initialize or connect to queue %s:", config.QueueName)
		log.Abort("%v", err)
	}
	defer queue.Close()

	dlq, err := bullmq.NewQueue(config.QueueName+"dlq", &bullmq.QueueOptions{Backend: redisQueueBackend})
	if err != nil {
		log.Error("Unable to initialize or connect to dead letter queue %sdlq:", config.QueueName)
		log.Abort("%v", err)
	}
	defer dlq.Close()
	log.Info("Done")

	mongoConnection, err := config.MongoConnection()
	if err != nil {
		log.Error("Invalid MongoDB config:")
		log.Abort("%v", err)
	}
	replicaSetName := mongoConnection.ReplicaSet
	if replicaSetName == "" {
		replicaSetName = "none"
	}
	log.Info("Connecting to MongoDB at %v (replica set '%s', database '%s')...", mongoConnection.Hosts, replicaSetName, config.MongoDB)
	log.Debug("Building mongo client...")
	// Credential instead of a connection string, so special characters in the
	// password don't need URL-encoding
	mongoOptions := options.Client().
		SetHosts(mongoConnection.Hosts).
		SetDirect(mongoConnection.Direct).
		SetRegistry(model.NewRegistry()).
		SetAuth(options.Credential{
			Username:   config.MongoUsername,
			Password:   config.MongoPassword,
			AuthSource: mongoConnection.AuthDB,
		})
	// With a set name the driver only accepts members of that set and finds the
	// primary even if only one host is listed
	if mongoConnection.ReplicaSet != "" {
		mongoOptions.SetReplicaSet(mongoConnection.ReplicaSet)
	}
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
	collection := mongoClient.Database(config.MongoDB).Collection(config.MongoCollection)
	log.Info("Done")

	switch config.Mode {
	case schedulerMode:
		scheduler.Start(context.Background(), queue, dlq, collection)

	case judgeMode:
		worker.Start(context.Background(), redisQueueBackend, config.QueueName, dlq, collection)
	}

	log.Info("Goodbye!")
}
