package repository

import "testing"

func TestHashAPIKey(t *testing.T) {
	// Postgres: SELECT encode(sha256('llm_demo_key_0001'::bytea), 'hex');
	const want = "77e8e55c6c55a7fd4728ba30f50510fab5d5be651dd5e83ec4cc9cf8b5a0cf6d"
	if got := HashAPIKey("llm_demo_key_0001"); got != want {
		t.Fatalf("HashAPIKey = %s, want %s", got, want)
	}
}
