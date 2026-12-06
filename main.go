package main

import (
	"strconv"

	"github.com/ds454/competition-judge/src/config"
	"github.com/ds454/competition-judge/src/log"

	bullmq "github.com/taskforcesh/bullmq-go"
	"github.com/taskforcesh/bullmq-go/redisbackend"
)

func main() {
	log.Debug("Loading config...")
	config := config.GetConfig()
	log.Debug("Done")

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
		log.Error("Unable to initialize or connect to queue:")
		log.Abort("%v", err)
	}
	defer queue.Close()
	log.Info("Done")

	log.Info("Connecting to MongoDB...")

}
