package config

import (
	"encoding/json"
	"strings"
	"sync"

	"github.com/caarlos0/env/v11"
	"github.com/ds454/competition-judge/src/log"
)

type Config struct {
	Mode           string `env:"ROLE,required"`
	QueueName      string `env:"QUEUE_NAME,required"`
	MaxConcurrency int    `env:"WORKER_MAX_CONCURRENCY,required"`

	// Job config
	AttemptsPerJob              int     `env:"ATTEMPTS_PER_JOB,required"`
	DelayBetweenFailuresSeconds int     `env:"DELAY_BETWEEN_FAILURES_S,required"`
	RetryJitterFactor           float64 `env:"RETRY_JITTER_FACTOR,required"`

	// Redis config
	RedisPort     string `env:"REDIS_PORT_NUMBER,required"`
	RedisHost     string `env:"REDIS_HOSTNAME,required"`
	RedisDB       int    `env:"REDIS_DATABASE,required"`
	RedisPassword string `env:"REDIS_PASSWORD,required"`

	// Mongo config, read like the competition service does. See mongo.go.
	MongoReplicaURIs string `env:"MONGO_REPLICA_URIS,required"`
	MongoReplicaSet  string `env:"MONGO_REPLICA_SET"` // optional
	MongoAuthDB      string `env:"MONGO_AUTH_DB"`     // optional, defaults to admin
	MongoDB          string `env:"MONGO_DB,required"`
	MongoCollection  string `env:"MONGO_COLLECTION,required"`
	MongoUsername    string `env:"MONGO_INITDB_ROOT_USERNAME,required"`
	MongoPassword    string `env:"MONGO_INITDB_ROOT_PASSWORD,required"`
	MongoPingTimeout int    `env:"MONGO_PING_TIMEOUT_SECONDS,required"`

	// Steam service config, same variables the competition service reads
	SteamServiceHost           string `env:"STEAM_SERVICE_HOST,required"`
	SteamServicePort           string `env:"STEAM_SERVICE_PORT,required"`
	SteamServiceTimeoutSeconds int    `env:"STEAM_SERVICE_TIMEOUT_S,required"`

	// Testing only. Optional, see AllowCheating.
	AllowCheatingRaw string `env:"ALLOW_CHEATING"`
}

// When true, an achievement counts no matter when it was unlocked, so ones
// earned before the competition started count too. Parsed like Java's
// Boolean.parseBoolean in the competition service: only "true" (case ignored)
// turns it on, anything else, including unset, leaves the check on.
func (c *Config) AllowCheating() bool {
	return strings.EqualFold(c.AllowCheatingRaw, "true")
}

var config Config
var configOnce sync.Once

func GetConfig() *Config {
	configOnce.Do(func() {
		log.Debug("Loading config from environment variables...")

		err := env.Parse(&config)
		if err != nil {
			log.Error("Unable to load server config from environment:")
			log.Abort("%v", err)
		}

		// The competition service also refuses blank values for these
		for name, value := range map[string]string{
			"MONGO_REPLICA_URIS":         config.MongoReplicaURIs,
			"MONGO_DB":                   config.MongoDB,
			"MONGO_INITDB_ROOT_USERNAME": config.MongoUsername,
			"MONGO_INITDB_ROOT_PASSWORD": config.MongoPassword,
		} {
			if javaIsBlank(value) {
				log.Abort("Missing required env variable '%s'", name)
			}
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
