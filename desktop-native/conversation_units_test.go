package main

import "testing"

func TestConversationUnitsFollowStructuralChanges(t *testing.T) {
	a := &preview{Live: &liveState{}}
	user := &message{User: true, Text: "question"}
	thought := &message{Kind: "thought", Text: "thinking"}
	tool := &message{Kind: "tool", Tool: "read_file", Status: "完成"}
	answer := &message{Text: "partial"}
	s := &session{Running: true, Messages: []*message{user, thought, tool, answer}}
	first := a.conversationUnits(s, -1)
	if len(first) != 2 || first[0].kind != "message" || first[1].kind != "process" || first[1].process.Answer != -1 {
		t.Fatalf("running units: %+v", first)
	}
	answer.Text = "partial reply"
	updated := a.conversationUnits(s, -1)
	if len(updated) != len(first) || updated[1] != first[1] {
		t.Fatal("streamed text unnecessarily changed the structural unit")
	}
	s.Running = false
	finished := a.conversationUnits(s, 3)
	if len(finished) != 2 || finished[1].process.Answer != 3 || finished[1].selected != 3 {
		t.Fatalf("finished units: %+v", finished)
	}
	s.Messages = append(s.Messages, &message{User: true, Text: "next"})
	more := a.conversationUnits(s, 3)
	if len(more) != 3 || more[2].kind != "message" || more[2].start != 4 {
		t.Fatalf("units after append: %+v", more)
	}
}
