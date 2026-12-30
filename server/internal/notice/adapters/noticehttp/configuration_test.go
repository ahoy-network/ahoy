package noticehttp_test

import (
	"testing"
)

func TestAConnectorDeclaresItsSettings(t *testing.T) {
	r := newRig(t)
	app, source := r.connect("Mail")
	app.want(422, "GET", "/settings", "")

	got := app.want(200, "PUT", "/settings", `{"settings":[
		{"id":"every","name":"Every","type":"number","default":5},
		{"id":"token","name":"Token","type":"secret","required":true}]}`)
	values, _ := got["values"].(map[string]any)
	if got["revision"] != 1.0 || values["every"] != "5" || values["token"] != "" {
		t.Fatalf("got %v", got)
	}
	token := "s3cret"
	_, err := r.svc.Configure(t.Context(), r.tenant, r.ann, source.ID, map[string]*string{"token": &token})
	r.ok(err)
	got = app.want(200, "GET", "/settings?after=1", "")
	if values, _ = got["values"].(map[string]any); got["revision"] != 2.0 || values["token"] != token {
		t.Fatalf("got %v", got)
	}
	app.want(204, "POST", "/settings", `{"revision":2,"problems":{"token":"it expired"}}`)
	app.want(409, "POST", "/settings", `{"revision":1,"problems":{}}`)
	app.want(204, "POST", "/settings", `{"revision":2,"problems":{}}`)
	if got = app.want(200, "GET", "/settings?after=2", ""); got["revision"] != 2.0 {
		t.Fatalf("nothing changed: %v", got)
	}
	app.want(400, "GET", "/settings?after=x", "")
	app.want(400, "POST", "/settings", `{"revision":2}`)
	for _, bad := range []string{
		`{}`,
		`{"settings":[{"id":"a","name":"A","type":"color"}]}`,
		`{"settings":[{"id":"a","name":"A","type":"text","env":"A"}]}`,
		`{"settings":[{"id":"a","name":"A","type":"text","default":{}}]}`,
		`{"settings":[{"id":"a","name":"A","type":"secret","default":"x"}]}`,
	} {
		app.want(400, "PUT", "/settings", bad)
	}
}
