package config

import (
	"encoding/json"
	"sync"

	"github.com/caarlos0/env/v11"
	"github.com/ds454/competition-judge/src/log"
)

type AuthConfig struct {
	Mode          string `env:"MODE,required"`
	QueueName     string `env:"QUEUE_NAME,required"`
	RedisPort     string `env:"MONGO_PORT,required"`
	RedisHost     string `env:"MONGO_HOST,required"`
	RedisDB       int    `env:"MONGO_DB,required"`
	RedisPassword string `env:"MONGO_PASSWORD,required"`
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
