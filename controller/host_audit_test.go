package controller

import (
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHostAuditResponsesHidePortsOnlyForConfiguredSources(t *testing.T) {
	dir := t.TempDir()
	snapshot, history := filepath.Join(dir, "snapshot.json"), filepath.Join(dir, "history")
	require.NoError(t, os.Mkdir(history, 0700))
	t.Setenv("SECURITY_AUDIT_SNAPSHOT_PATH", snapshot)
	t.Setenv("SECURITY_AUDIT_CLEANUP_PATH", dir)
	t.Setenv("SECURITY_AUDIT_HIDE_PORTS_FOR", "::ffff:192.0.2.10, 192.0.2.11")
	const event = `{"timestamp":1700000020,"id":"%s","ip":"%s","kind":"%s","remote_port":%d,"local_port":2222}`
	trustedSuccess := fmt.Sprintf(event, strings.Repeat("a", 64), "192.0.2.10", "ssh_success", 41000)
	trustedFailure := fmt.Sprintf(event, strings.Repeat("b", 64), "192.0.2.11", "ssh_failure", 41001)
	otherFailure := fmt.Sprintf(event, strings.Repeat("c", 64), "192.0.2.12", "ssh_failure", 41002)
	require.NoError(t, os.WriteFile(snapshot, []byte(`{"collected_at":1700000100,"ssh":"ok","fail2ban":"ok","events":[`+
		strings.Join([]string{trustedSuccess, trustedFailure, otherFailure}, ",")+`]}`), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(history, "2023-11-15.jsonl"),
		[]byte(strings.Join([]string{trustedSuccess, trustedFailure, otherFailure}, "\n")), 0600))
	for name, handler := range map[string]gin.HandlerFunc{"snapshot": GetHostAuditSnapshot, "history": ListHostAuditHistory} {
		t.Run(name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			ctx.Request = httptest.NewRequest("GET", "/?day=2023-11-15", nil)
			handler(ctx)
			require.Equal(t, 200, recorder.Code, recorder.Body.String())
			var response struct {
				Data struct {
					Events []map[string]any `json:"events"`
				} `json:"data"`
			}
			require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
			require.Len(t, response.Data.Events, 3)
			byIP := make(map[string]map[string]any)
			for _, row := range response.Data.Events {
				byIP[fmt.Sprint(row["ip"])] = row
			}
			assert.Equal(t, "ssh_success", byIP["192.0.2.10"]["kind"])
			assert.Equal(t, "ssh_failure", byIP["192.0.2.11"]["kind"])
			for _, source := range []string{"192.0.2.10", "192.0.2.11"} {
				assert.NotContains(t, byIP[source], "remote_port")
				assert.NotContains(t, byIP[source], "local_port")
			}
			assert.EqualValues(t, 41002, byIP["192.0.2.12"]["remote_port"])
			assert.EqualValues(t, 2222, byIP["192.0.2.12"]["local_port"])
		})
	}
}
