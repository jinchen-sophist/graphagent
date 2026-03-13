// Package config provides environment-based configuration for the graphagent application.
package config

import "os"

// Config holds all runtime configuration values.
type Config struct {
	Neo4j Neo4jConfig
	LLM   LLMConfig
}

// Neo4jConfig contains connection parameters for the Neo4j database.
type Neo4jConfig struct {
	// URI is the Bolt connection string, e.g. "bolt://localhost:7687".
	URI string
	// User is the Neo4j username.
	User string
	// Password is the Neo4j password.
	Password string
}

// LLMConfig contains parameters for the language model.
type LLMConfig struct {
	// APIKey is the Anthropic API key.
	APIKey string
	// Model is the Claude model ID, e.g. "claude-sonnet-4-6".
	Model string
	// MaxTokens is the maximum number of tokens for each LLM response.
	MaxTokens int
}

// Load reads configuration from environment variables, falling back to sensible defaults.
// Required environment variables:
//   - NEO4J_PASSWORD  - Neo4j password (no default)
//   - ANTHROPIC_API_KEY - Anthropic API key (no default)
//
// Optional environment variables (with defaults):
//   - NEO4J_URI     (default: bolt://localhost:7687)
//   - NEO4J_USER    (default: neo4j)
//   - LLM_MODEL     (default: claude-sonnet-4-6)
func Load() *Config {
	return &Config{
		Neo4j: Neo4jConfig{
			URI:      getEnv("NEO4J_URI", "bolt://localhost:7687"),
			User:     getEnv("NEO4J_USER", "neo4j"),
			Password: os.Getenv("NEO4J_PASSWORD"),
		},
		LLM: LLMConfig{
			APIKey:    os.Getenv("ANTHROPIC_API_KEY"),
			Model:     getEnv("LLM_MODEL", "claude-sonnet-4-6"),
			MaxTokens: 4096,
		},
	}
}

func getEnv(key, defaultValue string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return defaultValue
}
