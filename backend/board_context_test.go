package main

import (
	"fmt"
	"strings"
	"testing"
)

func TestBoardContextCollapsesOldDoneTasks(t *testing.T) {
	var st State
	st.Project.Phase = "done"
	for i := 1; i <= 12; i++ {
		st.Tasks = append(st.Tasks, &Task{ID: i, Status: "done", Role: "developer", Title: fmt.Sprintf("tytul-%d.", i)})
	}
	st.Tasks = append(st.Tasks, &Task{ID: 13, Status: "todo", Role: "developer", Title: "otwarte"})
	got := boardContext(st)
	for i := 1; i <= 7; i++ {
		if strings.Contains(got, fmt.Sprintf("tytul-%d.", i)) {
			t.Fatalf("zadanie #%d powinno być zwinięte:\n%s", i, got)
		}
	}
	for _, want := range []string{"Zakończone wcześniej (7): #1–#7", "tytul-8.", "tytul-12.", "#13 [todo]"} {
		if !strings.Contains(got, want) {
			t.Fatalf("brak %q w:\n%s", want, got)
		}
	}
}

func TestIDRanges(t *testing.T) {
	if got := idRanges([]int{1, 2, 3, 5, 7, 8}); got != "#1–#3, #5, #7–#8" {
		t.Fatal(got)
	}
}
