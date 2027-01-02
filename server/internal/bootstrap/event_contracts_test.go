package bootstrap_test

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"go/ast"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/agentsession"
	"github.com/ahoy-network/ahoy/server/internal/auth"
	"github.com/ahoy-network/ahoy/server/internal/botpack"
	"github.com/ahoy-network/ahoy/server/internal/botrun"
	"github.com/ahoy-network/ahoy/server/internal/bottool"
	"github.com/ahoy-network/ahoy/server/internal/botturn"
	"github.com/ahoy-network/ahoy/server/internal/connectedapp"
	"github.com/ahoy-network/ahoy/server/internal/contextdoc"
	"github.com/ahoy-network/ahoy/server/internal/draft"
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/inbox"
	"github.com/ahoy-network/ahoy/server/internal/machine"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/panel"
	"github.com/ahoy-network/ahoy/server/internal/permission"
	"github.com/ahoy-network/ahoy/server/internal/person"
	"github.com/ahoy-network/ahoy/server/internal/picture"
	"github.com/ahoy-network/ahoy/server/internal/push"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/schedule"
	"github.com/ahoy-network/ahoy/server/internal/team"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
	"github.com/ahoy-network/ahoy/server/internal/workspacekey"
)

var update = flag.Bool("update", false, "rewrite the event contracts in testdata/events")

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// eventSamples has one event of every type and version Ahoy publishes.
func eventSamples() []event.Event {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	tenant := must(identity.ParseTenantID("11111111-1111-4111-8111-111111111111"))
	user := must(identity.ParseUserID("22222222-2222-4222-8222-222222222222"))
	org := must(identity.ParseOrganizationID("33333333-3333-4333-8333-333333333333"))
	ws := must(identity.ParseWorkspaceID("44444444-4444-4444-8444-444444444444"))

	session := auth.Session{Tenant: tenant, User: user, Organization: org, Name: "Ann", Email: "ann@acme.test", CreatedAt: at}
	acme := team.Team{Tenant: tenant, Organization: org, Slug: "acme", Name: "Acme", CreatedAt: at}
	ann := person.Person{Tenant: tenant, User: user, Organization: org, Handle: "ann", CreatedAt: at}
	laptop := workspace.Workspace{ID: ws, Tenant: tenant, Owner: user, Handle: "ann-laptop", CreatedAt: at, UpdatedAt: at}
	bob := must(identity.ParseUserID("55555555-5555-4555-8555-555555555555"))
	launch := room.New(tenant, room.Settings{Slug: "launch", Name: "Launch"}, at)
	launch.ID = must(identity.ParseRoomID("66666666-6666-4666-8666-666666666666"))
	agent := room.Member{
		ID:     must(identity.ParseMemberID("77777777-7777-4777-8777-777777777777")),
		Tenant: tenant, Room: launch.ID, Kind: room.KindAgent, MemberTenant: tenant, User: user, Workspace: ws,
		Role: room.RoleMember, AddedBy: user, JoinedAt: at,
	}
	laptopKey := workspacekey.Key{
		ID:     must(identity.ParseWorkspaceKeyID("aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee")),
		Tenant: tenant, Workspace: ws, Owner: user, Name: "laptop", CreatedAt: at,
	}
	macbook := machine.Machine{
		ID:     must(identity.ParseMachineID("dddddddd-dddd-4ddd-8ddd-dddddddddddd")),
		Tenant: tenant, User: user, Name: "macbook", CreatedAt: at,
	}
	phone := push.Device{ID: must(identity.ParsePushDeviceID("eeeeeeee-dddd-4ddd-8ddd-dddddddddddd")), Tenant: tenant, User: user, Name: "iPhone", CreatedAt: at}
	claude := connectedapp.App{
		ID:     must(identity.ParseConnectedAppID("cccccccc-dddd-4ccc-8ccc-cccccccccccc")),
		Tenant: tenant, User: user, Client: "https://claude.ai/oauth/mcp-oauth-client-metadata", Name: "Claude", ConnectedAt: at,
	}
	chat := agentsession.Session{
		Ref: agentsession.Ref{
			ID:         must(identity.ParseAgentSessionID("eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee")),
			Credential: agentsession.Credential{Machine: macbook.ID},
		},
		Tenant: tenant, Workspace: ws, Owner: user, Tool: "claude-code", AttachedAt: at, ExpiresAt: at,
	}
	files := []identity.FileID{must(identity.ParseFileID("34343434-3434-4434-8434-343434343434"))}
	prepared := draft.Draft{
		ID:     must(identity.ParseDraftID("12121212-1212-4212-8212-121212121212")),
		Tenant: tenant, Owner: user, Workspace: ws, Room: launch.ID, Message: must(identity.ParseMessageID("88888888-8888-4888-8888-888888888888")),
		Origin: draft.OriginAsked, State: draft.StateReady, CreatedAt: at, UpdatedAt: at,
	}
	said := message.Message{
		ID:     must(identity.ParseMessageID("88888888-8888-4888-8888-888888888888")),
		Tenant: tenant, Room: launch.ID, Seq: 4, Rev: 9,
		Thread:   must(identity.ParseMessageID("99999999-9999-4999-8999-999999999999")),
		Author:   message.Author{Tenant: tenant, Participant: agent.Participant()},
		Mentions: []message.Mention{{Participant: room.Participant{User: bob}, Handle: "bob"}}, CreatedAt: at,
		Files: []file.Info{{ID: files[0], Name: "plan.pdf", Size: 10}},
	}
	item := inbox.Item{
		ID:     must(identity.ParseInboxItemID("aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa")),
		Tenant: tenant, Owner: user, Workspace: ws, Room: launch.ID, Message: said.ID,
		Reason: inbox.ReasonMention, State: inbox.StatePending, Hold: inbox.HoldRoomPaused, CreatedAt: at, UpdatedAt: at,
	}
	sentry := notice.Source{
		ID:     must(identity.ParseNoticeSourceID("56565656-5656-4656-8656-565656565656")),
		Tenant: tenant, Room: launch.ID, Name: "Sentry", CreatedBy: user, CreatedAt: at,
	}
	linked := notice.Link{Tenant: tenant, Source: sentry.ID, Workspace: ws, Owner: user, Grants: notice.Grants{"reply": notice.GrantAsk}, CreatedAt: at}
	asked := notice.Call{
		ID:     must(identity.ParseConnectorCallID("57575757-5757-4757-8757-575757575757")),
		Tenant: tenant, Source: sentry.ID, Room: launch.ID, Workspace: ws, Owner: user, Tool: "cancel", CreatedAt: at, UpdatedAt: at,
	}
	runner := botrun.Runner{ID: must(identity.ParseBotRunnerID("91919191-9191-4191-8191-919191919191")), Tenant: tenant, By: user, CreatedAt: at}
	packed := botpack.Setup{
		Tenant: tenant, Program: identity.ProgramOf(ws), Package: must(identity.ParseBotPackageID("90909090-9090-4090-8090-909090909090")), UpdatedAt: at,
	}
	wanted := bottool.Call{
		ID: must(identity.ParseBotToolCallID("93939393-9393-4393-8393-939393939393")), Tenant: tenant, Bot: ws, Owner: user, CreatedAt: at,
		Tool: must(identity.ParseBotToolID("92929292-9292-4292-8292-929292929292")), Room: must(identity.ParseRoomID("94949494-9494-4494-8494-949494949494")),
		State: bottool.CallApproved,
	}
	hands := botturn.Turn{Tenant: tenant, Bot: ws, Owner: user, Place: 1, State: botturn.StateBot, Ended: botturn.EndGiven}
	needs := botturn.Ask{
		ID: must(identity.ParseBotAskID("95959595-9595-4595-8595-959595959595")), Tenant: tenant, Bot: ws, Owner: user, CreatedAt: at,
		Room: must(identity.ParseRoomID("94949494-9494-4494-8494-949494949494")),
	}
	linear := bottool.Tool{
		ID: must(identity.ParseBotToolID("92929292-9292-4292-8292-929292929292")), Tenant: tenant, AddedBy: user, AddedAt: at,
		Offer: bottool.Offer{Name: "app.linear/linear", Title: "Linear", Address: "https://mcp.linear.app/mcp"},
	}
	standup := schedule.Schedule{
		ID:     must(identity.ParseScheduleID("78787878-7878-4878-8878-787878787878")),
		Tenant: tenant, Room: launch.ID, User: user, Body: "Daily?", NextAt: at, CreatedAt: at,
	}
	invitation := room.Invitation{
		ID:     must(identity.ParseInvitationID("bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb")),
		Tenant: tenant, Room: launch.ID, Kind: room.InvitationEmail, Role: room.RoleMember, Email: "bob@acme.test",
		TeamInvitation: "cccccccc-cccc-4ccc-8ccc-cccccccccccc", Issued: true, MaxUses: 1, InvitedBy: user, CreatedAt: at,
	}
	welcome := team.Invitation{
		ID:     must(identity.ParseInvitationID("abababab-abab-4bab-8bab-abababababab")),
		Tenant: tenant, Kind: team.InvitationEmail, State: team.InvitationOpen, Email: "bob@acme.test", ProviderID: invitation.TeamInvitation,
		Role: permission.RoleMember, Rooms: []identity.RoomID{launch.ID}, MaxUses: 1, InvitedBy: user, DecidedBy: user, CreatedAt: at,
	}
	goal := contextdoc.Version{
		Section: contextdoc.SectionGoal, Number: 3, RevertedFrom: 1,
		Author: contextdoc.Author{Tenant: tenant, Participant: room.Participant{User: bob}}, CreatedAt: at,
	}
	proposal := contextdoc.Proposal{
		ID:      must(identity.ParseContextProposalID("dddddddd-dddd-4ddd-8ddd-dddddddddddd")),
		Section: contextdoc.SectionGoal, Base: 3, State: contextdoc.ProposalPending, CreatedAt: at,
		Author: contextdoc.Author{Tenant: tenant, Participant: room.Participant{User: bob, Workspace: laptop.ID}},
	}
	approved := proposal
	approved.State, approved.Version, approved.DecidedBy, approved.DecidedAt = contextdoc.ProposalApproved, 4, user, &at
	return []event.Event{
		contextdoc.NewChanged(contextdoc.OfRoom(tenant, launch.ID), goal, contextdoc.Access{Label: launch.Label()}),
		contextdoc.NewProposed(contextdoc.OfRoom(tenant, launch.ID), proposal, contextdoc.Access{Label: launch.Label()}),
		contextdoc.NewProposalDecided(contextdoc.OfRoom(tenant, launch.ID), approved, contextdoc.Access{Label: launch.Label(), Tenant: tenant}),
		draft.NewAsked(prepared),
		draft.NewReady(prepared, files),
		draft.NewSent(prepared, files),
		draft.NewDropped(prepared, files),
		file.NewPolicyChanged(tenant, user, file.DefaultPolicy(), at),
		inbox.NewReceived(item, event.Actor{Tenant: tenant, User: bob}),
		inbox.NewDecided(item, inbox.ActionApprove),
		inbox.NewReopened(item, event.Actor{Tenant: tenant, User: bob}),
		inbox.NewWithdrawn(item, at),
		message.NewPosted(said, launch.Label(), 9),
		message.NewEdited(said, launch.Label(), 10, at),
		message.NewDeleted(said, files, launch.Label(), 11, event.Actor{Tenant: tenant, User: bob}, at),
		message.NewDelivered(said, 12, at),
		auth.NewSignedIn(session), team.NewCreated(acme, user), team.NewRenamed(acme, user, at), team.NewRoleChanged(tenant, user, bob, permission.RoleAdmin, at),
		team.NewLeft(tenant, user, bob, at), team.NewReturned(tenant, bob, at), team.NewDeleted(acme, user, at),
		team.NewEntered(acme, team.Visitor{User: user, Name: "Ann", Email: "ann@acme.test"}, at),
		team.NewArrived(tenant, bob, at), team.NewDoorChanged(tenant, user, team.Door{Policy: team.InviteApproval, Paused: true}, at),
		team.NewInvitationMade(welcome), team.NewInvitationDecided(welcome, at), team.NewInvitationRevoked(welcome, user, at), team.NewInvitationUsed(welcome, bob, at),
		auth.NewSignedOut(session, at),
		person.NewJoined(ann),
		person.NewHandleChanged(ann, "annie", at),
		person.NewProfileChanged(ann, []string{"title", "status"}, at),
		picture.NewChanged(tenant, user, picture.OfAgent(ws), false, at),
		workspace.NewCreated(laptop),
		workspace.NewUpdated(laptop, []string{"name"}),
		workspace.NewDeleted(laptop, user),
		workspace.NewHandedOver(laptop, bob, user, at),
		workspacekey.NewCreated(laptopKey),
		workspacekey.NewRevoked(laptopKey, at),
		push.NewDeviceAdded(phone),
		push.NewDeviceRemoved(phone, at),
		machine.NewSignedIn(macbook),
		machine.NewRevoked(macbook, at),
		machine.NewLimitChanged(macbook, at),
		connectedapp.NewConnected(claude),
		connectedapp.NewDisconnected(claude, at),
		agentsession.NewAttached(chat),
		agentsession.NewDetached(chat, agentsession.ReasonReplaced, at),
		agentsession.NewReturned(chat, at),
		room.NewCreated(launch, user),
		room.NewUpdated(launch, user, []string{"topic"}),
		room.NewCreationChanged(tenant, user, room.Creation{Who: room.CreatorsChosen, People: []identity.UserID{bob}}, at),
		room.NewDeleted(launch, user, []string{invitation.TeamInvitation}, []identity.UserID{user}, at),
		room.NewTransferred(launch, user, bob, user, at),
		room.NewInvitationCreated(launch, invitation),
		room.NewInvitationRevoked(launch, invitation, user, at),
		room.NewInvitationUsed(launch, invitation, bob, at),
		room.NewMemberAdded(launch, agent),
		room.NewMemberRemoved(launch, agent, bob, at),
		room.NewMemberRoleChanged(launch, agent, room.RoleObserver, bob, at),
		notice.NewSourceCreated(sentry),
		notice.NewSourceRemoved(sentry, bob, at),
		notice.NewSourceAdopted(sentry, bob, at),
		notice.NewSourceChanged(sentry, bob, []string{"events", "settings"}, at),
		notice.NewSourcePaired(sentry, true, at),
		notice.NewSourceMoved(sentry, launch.ID, at),
		notice.NewToolsChanged(sentry, at),
		notice.NewAgentLinked(sentry, linked, at),
		notice.NewAgentUnlinked(sentry, linked, bob, at),
		notice.NewCallRequested(sentry, asked),
		notice.NewCallDecided(sentry, asked, true),
		panel.NewChanged(panel.Panel{Ref: panel.Ref{Source: sentry.ID, Page: "today"}, Tenant: tenant, Room: launch.ID, Shown: true, UpdatedBy: user, UpdatedAt: at}),
		bottool.NewAdded(linear),
		bottool.NewRemoved(linear, user, at),
		bottool.NewRegistered(linear, user, at),
		bottool.NewConnected(linear, ws, user, at),
		bottool.NewDisconnected(linear, ws, user, at),
		bottool.NewRuled(linear, ws, user, at),
		bottool.NewCallAsked(linear, wanted),
		bottool.NewCallDecided(linear, wanted, at),
		botturn.NewMoved(hands, at),
		botturn.NewAsked(needs),
		botturn.NewAnswered(needs, at),
		schedule.NewCreated(standup),
		botpack.NewInstalled(packed, user),
		botpack.NewConfigured(packed, user, []string{"tone", "conversations"}),
		botrun.NewAsked(botrun.Run{Tenant: tenant, Program: identity.ProgramOf(ws)}, botpack.KindBot, user, botrun.ActionOn, at),
		botrun.NewMoved(botrun.Run{Tenant: tenant, Program: identity.ProgramOf(ws), Runner: runner.ID}, botpack.KindBot, user, at),
		botrun.NewRunnerAdded(runner),
		botrun.NewRunnerRenamed(runner, user, at),
		botrun.NewRunnerKeyChanged(runner, user, at),
		botrun.NewRunnerRemoved(runner, user, at),
		schedule.NewDeleted(standup, at),
		schedule.NewStopped(standup, at),
		room.NewAgentHearsChanged(launch, agent, room.HearsNotices, at),
		room.NewAgentTrustChanged(launch, agent, true, at),
	}
}

// TestEventContracts: stored events outlive a deploy and other domains decode
// them, so a payload may only gain fields. Renaming or removing one needs a
// new version, with its own sample and file.
func TestEventContracts(t *testing.T) {
	for _, e := range eventSamples() {
		name := fmt.Sprintf("%s.v%d.json", e.Type, e.Version)
		t.Run(name, func(t *testing.T) {
			var got bytes.Buffer
			if err := json.Indent(&got, e.Payload, "", "  "); err != nil {
				t.Fatal(err)
			}
			got.WriteByte('\n')
			file := filepath.Join("testdata", "events", name)
			if *update {
				if err := os.WriteFile(file, got.Bytes(), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(file)
			if err != nil {
				t.Fatalf("no contract for this event; run `go test ./internal/bootstrap -run TestEventContracts -update`: %v", err)
			}
			if !bytes.Equal(got.Bytes(), want) {
				t.Errorf("payload changed. Added a field? Run with -update. Renamed or removed one? Publish v%d instead.\ngot:\n%swant:\n%s",
					e.Version+1, got.Bytes(), want)
			}
		})
	}
}

// TestEveryEventHasAContract compares the Event* constants of every events.go
// with the samples.
func TestEveryEventHasAContract(t *testing.T) {
	sampled := map[string]bool{}
	for _, e := range eventSamples() {
		sampled[e.Type] = true
	}
	declared := 0
	for _, f := range sources(t, false) {
		if path.Base(f.rel) != "events.go" {
			continue
		}
		for _, decl := range f.file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.CONST {
				continue
			}
			for _, spec := range gen.Specs {
				vs := spec.(*ast.ValueSpec)
				for i, name := range vs.Names {
					if !strings.HasPrefix(name.Name, "Event") || i >= len(vs.Values) {
						continue
					}
					lit, ok := vs.Values[i].(*ast.BasicLit)
					if !ok {
						t.Errorf("%s: %s must be a string literal", f.rel, name.Name)
						continue
					}
					declared++
					if typ, _ := strconv.Unquote(lit.Value); !sampled[typ] {
						t.Errorf("%s: %s has no sample in eventSamples", f.rel, name.Name)
					}
				}
			}
		}
	}
	if declared != len(sampled) {
		t.Errorf("%d event types declared in events.go files, %d sampled", declared, len(sampled))
	}
}
