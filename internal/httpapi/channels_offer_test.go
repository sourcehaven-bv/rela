package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// notOffered marks each type of each channel `offer: false` in app's
// data-entry config, as data-entry.yaml `channels:` does.
func notOffered(app *App, types map[string][]string) {
	offer := false
	channelsCfg := map[string]dataentryconfig.ChannelPresentation{}
	for channelType, messageTypes := range types {
		messages := map[string]dataentryconfig.MessagePresentation{}
		for _, mt := range messageTypes {
			messages[mt] = dataentryconfig.MessagePresentation{Offer: &offer}
		}
		channelsCfg[channelType] = dataentryconfig.ChannelPresentation{Messages: messages}
	}
	app.Cfg().Channels = channelsCfg
}

// TestChannels_OfferFalseStillPostsOverAPI pins that `offer: false` only
// keeps a message type out of the web app's composer (TKT-WC63SNN, e2e
// channels "message types people do not post"). The client reads the flag
// from `_config`; the post path never reads it, so this test is a tripwire
// against a future server-side filter: the API still accepts a post of
// that type, the message shows, and a type that moves the session moves it.
func TestChannels_OfferFalseStillPostsOverAPI(t *testing.T) {
	env := newChannelEnvWith(t, channelPolicy, func(app *App) {
		notOffered(app, map[string][]string{"room": {"text"}, "incident": {"contained"}})
	})
	req := httptest.NewRequest(http.MethodGet, "/api/v1/_config", http.NoBody)
	req.Header.Set(testUserHeader, "bob")
	rec := httptest.NewRecorder()
	uiRouter(env.app).ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	served := decodeAs[v1.Config](t, rec.Body.Bytes()).Channels
	for channelType, messageType := range map[string]string{"room": "text", "incident": "contained"} {
		offer := served[channelType].Messages[messageType].Offer
		require.NotNil(t, offer, "_config does not carry offer for %s.%s", channelType, messageType)
		require.False(t, *offer, "%s.%s", channelType, messageType)
	}

	posted := env.postText(t, "bob", roomPath, "Reading the code.")
	code, b := env.get(t, "alice", roomPath+"/messages")
	require.Equal(t, http.StatusOK, code, "%s", b)
	page := decodeAs[v1.MessagePage](t, b)
	require.NotEmpty(t, page.Messages)
	last := page.Messages[len(page.Messages)-1]
	require.Equal(t, posted.Seq, last.Seq)
	require.Equal(t, "Reading the code.", last.Props["body"])

	resp, b := env.do(t, "bob", http.MethodPost, incidentPath+"/messages", `{"type":"contained"}`, nil)
	require.Equal(t, http.StatusCreated, resp.StatusCode, "%s", b)
	code, b = env.get(t, "bob", incidentPath)
	require.Equal(t, http.StatusOK, code, "%s", b)
	head := decodeAs[v1.ChannelHead](t, b)
	require.NotNil(t, head.Channel.Session)
	require.Equal(t, "contained", head.Channel.Session.State)
}
