package config

import (
	"encoding/json"
	"sync"

	"github.com/caarlos0/env/v11"
	"github.com/ds454/competition-judge/src/log"
)

type AuthConfig struct {
	Mode             string `env:"ROLE,required"`
	QueueName        string `env:"QUEUE_NAME,required"`
	MaxConcurrency   int    `env:"WORKER_MAX_CONCURRENCY,required"`
	RedisPort        string `env:"REDIS_PORT_NUMBER,required"`
	RedisHost        string `env:"REDIS_HOSTNAME,required"`
	RedisDB          int    `env:"REDIS_DATABASE,required"`
	RedisPassword    string `env:"REDIS_PASSWORD,required"`
	MongoPort        string `env:"MONGO_PORT,required"`
	MongoHost        string `env:"DBHOST,required"`
	MongoDB          string `env:"MONGO_DB,required"`
	MongoUsername    string `env:"MONGO_INITDB_ROOT_USERNAME,required"`
	MongoPassword    string `env:"MONGO_INITDB_ROOT_PASSWORD,required"`
	MongoReplicaSet  string `env:"MONGO_REPLICA_SET,required"`
	MongoPingTimeout int    `env:"MONGO_PING_TIMEOUT_SECONDS,required"`
}

var config AuthConfig
var configOnce sync.Once

func GetConfig() *AuthConfig {
	configOnce.Do(func() {
		log.Debug("Loading config from environment variables...")

		err := env.Parse(&config)
		if err != nil {
			log.Error("Unable to load server config from environment:")
			log.Abort("%v", err)
		}

		log.Debug("Done:")
		val, err := json.MarshalIndent(config, "", "\t")
		if err != nil {
			log.Abort("Problem encoding server config as a string")
		}

		log.Info("Config: %s", val)
	})

	return &config
}
