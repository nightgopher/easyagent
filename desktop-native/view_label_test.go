package main

import "testing"

func TestMyGoLabelFollowsModuleVersion(t *testing.T) {
	if got := mygoLabel(); got != "MyGo 1.0.0-beta.10" {
		t.Fatalf("label %q does not match go.mod", got)
	}
}
