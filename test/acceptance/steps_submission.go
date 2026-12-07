package acceptance

import (
	"fmt"
	"net/http"

	"github.com/Barney241/agentmark/internal/client"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/transcript"
)

const sampleDiff = `diff --git a/handlers.go b/handlers.go
index 0000000..1111111 100644
--- a/handlers.go
+++ b/handlers.go
@@ -1 +1,2 @@
 package main
+var greeting = "hello"
`

func (w *world) uploadViaAPI(p *person, taskID, diff, key string) (apiResult, error) {
	assignment, err := w.assignmentFor(p, taskID)
	if err != nil {
		return apiResult{}, err
	}
	if key == "" {
		key = "key-" + assignment.Id
	}
	trajectory, err := transcript.Encode(&model.Trajectory{Version: 1, AssignmentTaskID: assignment.Id, TaskID: taskID, RootCommit: assignment.GetString("root_commit")})
	if err != nil {
		return apiResult{}, err
	}
	meta := client.SubmissionMeta{
		AssignmentTaskID: assignment.Id,
		IdempotencyKey:   key,
		ClientVersion:    "acceptance",
		Answers:          []model.Answer{{Q: client.Questions[0], A: "It limits logins."}, {Q: client.Questions[1], A: "Through the handler test."}},
		DiffStats:        model.DiffStats{Files: 1, Added: 1, Paths: []string{"handlers.go"}},
	}
	body, contentType, err := client.MultipartBody(meta, []byte(diff), trajectory)
	if err != nil {
		return apiResult{}, err
	}
	d, err := w.currentDevice(p)
	if err != nil {
		return apiResult{}, err
	}
	rec := w.app.Do(http.MethodPost, "/api/am/submissions", string(body), map[string]string{
		"Content-Type": contentType, "Authorization": "Bearer " + d.token(), "X-Forwarded-For": defaultIP,
	})
	l := w.loop()
	l.previous, l.response = l.response, responseOf(rec)
	return l.response, nil
}

func (w *world) submitViaAPI(p *person, taskID, diff, key string) error {
	res, err := w.uploadViaAPI(p, taskID, diff, key)
	if err != nil {
		return err
	}
	if res.status != http.StatusCreated {
		return fmt.Errorf("submit %s: %d %s", taskID, res.status, res.body)
	}
	return nil
}
