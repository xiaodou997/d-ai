package console

import (
	"github.com/go-chi/chi/v5"
	"io"
	"net/http"
	"xiaodou/dai/internal/ai/asynctask"
	app "xiaodou/dai/internal/ai/workspace/application"
	"xiaodou/dai/internal/ai/workspace/ports"
)

func (s *Console) handlePresentationSubmit(w http.ResponseWriter, r *http.Request) {
	subject, ok := s.consoleRuntimeSubject(w, r)
	if !ok {
		return
	}
	if _, e := presentationActor(*subject); e != nil {
		writeConsoleImageTaskErr(w, presentationError(e))
		return
	}
	if s.asyncTasks == nil || s.presentationLibrary == nil {
		writeErr(w, 503, BizErrInternal, "文稿服务暂不可用")
		return
	}
	key := r.Header.Get("Idempotency-Key")
	if e := app.ValidateMutation(ports.Mutation{IdempotencyKey: key}, false); e != nil {
		writeConsoleImageTaskErr(w, presentationError(e))
		return
	}
	raw, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 32000))
	if e != nil {
		writeErr(w, 400, BizErrBadRequest, "主题内容过长")
		return
	}
	created, e := s.asyncTasks.Submit(r.Context(), asynctask.SubmitRequest{Subject: *subject, Type: presentationTaskType, ContentType: r.Header.Get("Content-Type"), Body: raw, IdempotencyKey: key})
	if e != nil {
		writeConsoleImageTaskErr(w, e)
		return
	}
	writeJSON(w, http.StatusAccepted, struct {
		ID        string `json:"id"`
		Duplicate bool   `json:"duplicate"`
	}{created.ID, created.Duplicate})
}
func (s *Console) handlePresentationTasks(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	subject, ok := s.consoleRuntimeSubject(w, r)
	if !ok {
		return
	}
	if _, e := presentationActor(*subject); e != nil {
		writeConsoleImageTaskErr(w, presentationError(e))
		return
	}
	if s.asyncTasks == nil {
		writeErr(w, 503, BizErrInternal, "文稿服务暂不可用")
		return
	}
	page, e := s.asyncTasks.List(r.Context(), *subject, asynctask.ListFilter{Types: []string{presentationTaskType}, Limit: 20, StartingAfter: r.URL.Query().Get("starting_after")})
	if e != nil {
		writeConsoleImageTaskErr(w, e)
		return
	}
	out := portalTaskListDTO{Items: []portalTaskDTO{}, HasMore: page.HasMore}
	for _, v := range page.Data {
		out.Items = append(out.Items, portalTaskDTOFromView(v, *subject, false))
	}
	writeOK(w, out)
}
func (s *Console) handlePresentationTask(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	subject, ok := s.consoleRuntimeSubject(w, r)
	if !ok {
		return
	}
	if _, e := presentationActor(*subject); e != nil {
		writeConsoleImageTaskErr(w, presentationError(e))
		return
	}
	if s.asyncTasks == nil {
		writeErr(w, 503, BizErrInternal, "文稿服务暂不可用")
		return
	}
	v, e := s.asyncTasks.Get(r.Context(), *subject, chi.URLParam(r, "taskID"))
	if e != nil {
		writeConsoleImageTaskErr(w, e)
		return
	}
	if v.Type != presentationTaskType {
		writeConsoleImageTaskErr(w, asynctask.ErrNotFound)
		return
	}
	writeOK(w, portalTaskDTOFromView(v, *subject, true))
}
