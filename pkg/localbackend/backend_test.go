package localbackend

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/ai"
	"github.com/Sourcehaven-BV/rela/internal/hostconfig"
)

func TestCheckHostFile(t *testing.T) {
	require.NoError(t, checkHostFile(hostconfig.AIFile, []byte("base_url: http://localhost:1\nmodel: m\n")))
	require.Error(t, checkHostFile(hostconfig.AIFile, []byte("model: m\n")))
	require.NoError(t, checkHostFile(hostconfig.MailFile, []byte("transport: memory\nfrom: rela@example.com\n")))
	require.Error(t, checkHostFile(hostconfig.MailFile, []byte("transport: carrier-pigeon\n")))
}

func TestCheckHostFile_RefusesKeyInAIConfig(t *testing.T) {
	err := checkHostFile(hostconfig.AIFile, []byte("base_url: http://localhost:1/v1\nmodel: m\napi_key: sk-x\n"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), ai.SecretKey)
}
