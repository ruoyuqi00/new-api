package interactioncapture

import "net/http"
import "github.com/QuantumNous/new-api/common"

func (s *Store) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		http.Error(w, "method not allowed", 405)
		return
	}
	b, _ := common.Marshal(s.Snapshot())
	w.Header().Set("Content-Type", "application/json")
	w.Write(b)
}
