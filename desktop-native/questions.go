package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type userQuestion struct {
	Question string           `json:"question"`
	Header   string           `json:"header"`
	Multi    bool             `json:"multiSelect"`
	Options  []questionOption `json:"options"`
}
type questionOption struct {
	Label       string `json:"label"`
	Description string `json:"description"`
	Preview     string `json:"preview"`
}
type questionAnswer struct {
	Selected []string `json:"selected"`
	Text     string   `json:"text,omitempty"`
}
type questionForm struct {
	Answers []questionAnswer
	Other   []bool
}

func parseNativeQuestions(raw any) []userQuestion {
	data, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var args struct {
		Questions []userQuestion `json:"questions"`
	}
	if json.Unmarshal(data, &args) != nil || len(args.Questions) == 0 || len(args.Questions) > 4 {
		return nil
	}
	for _, q := range args.Questions {
		if strings.TrimSpace(q.Question) == "" || len(q.Options) < 2 || len(q.Options) > 4 {
			return nil
		}
		for _, option := range q.Options {
			if strings.TrimSpace(option.Label) == "" {
				return nil
			}
		}
	}
	return args.Questions
}
func nativeAnswersComplete(questions []userQuestion, answers []questionAnswer) bool {
	if len(questions) == 0 || len(questions) != len(answers) {
		return false
	}
	for i, q := range questions {
		answer := answers[i]
		if utf8.RuneCountInString(answer.Text) > 4000 {
			return false
		}
		count := len(answer.Selected)
		if strings.TrimSpace(answer.Text) != "" {
			count++
		}
		if count == 0 || !q.Multi && count != 1 {
			return false
		}
		seen := map[string]bool{}
		for _, label := range answer.Selected {
			valid := false
			for _, o := range q.Options {
				if o.Label == label {
					valid = true
				}
			}
			if !valid || seen[label] {
				return false
			}
			seen[label] = true
		}
	}
	return true
}
func (a *preview) questionFields(s *session, value confirmation) {
	questions := parseNativeQuestions(value.Args)
	form := questionForm{Answers: make([]questionAnswer, len(questions)), Other: make([]bool, len(questions))}
	busy := live(func() bool { return a.Live.Loading["confirm/"+s.RemoteID] })
	run := s.runID()
	stillCurrent := func() bool {
		return a.current() == s && s.runID() == run && len(s.Confirmations) > 0 && s.Confirmations[0].ID == value.ID && !busy()
	}
	ui.Column().Key(s.RemoteID+"/"+value.ID).Style(style.Gap(10), style.MinWidth(0)).Children(func() {
		if len(questions) == 0 {
			ui.Text("问题格式无效，请跳过后让 Agent 重新提问。").Style(style.TextColor(style.Palette.Danger), style.FontSize(12))
		}
		ui.ScrollView().Style(style.MaxHeight(350), style.MinWidth(0)).Children(func() {
			ui.Column().Style(style.Gap(14)).Children(func() {
				for index, q := range questions {
					ui.Column().Key(index).Style(style.Gap(6)).Disabled(busy).Children(func() {
						ui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
							if q.Header != "" {
								ui.Text(q.Header).Style(style.FontSize(10), style.Padding(3, 6), style.Background(style.Palette.Accent.Alpha(.1)), style.Radius(4))
							}
							ui.Text(q.Question).Style(style.FontSize(13), style.FontWeight(600))
							if q.Multi {
								a.note("可多选")
							}
						})
						picked := ui.NewSignal("")
						if !q.Multi {
							ui.Watch(live(func() string {
								if form.Other[index] {
									return "__other__"
								}
								if len(form.Answers[index].Selected) > 0 {
									return form.Answers[index].Selected[0]
								}
								return ""
							}), func(choice, _ string) { picked.Set(choice) })
						}
						ui.RadioGroup(func() {
							for _, option := range q.Options {
								ui.Column().Key(option.Label).Style(style.Gap(3), style.Padding(6, 8), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(6)).Children(func() {
									if q.Multi {
										selected := ui.NewSignal(false)
										ui.Watch(live(func() bool { return slices.Contains(form.Answers[index].Selected, option.Label) }), func(value, _ bool) { selected.Set(value) })
										ui.Checkbox(selected, option.Label).OnChange(tap(func() {
											choices := slices.DeleteFunc(form.Answers[index].Selected, func(label string) bool { return label == option.Label })
											if selected.Peek() {
												choices = append(choices, option.Label)
											}
											form.Answers[index].Selected = choices
										}))
									} else {
										ui.Radio(picked, option.Label, option.Label).OnChange(tap(func() {
											form.Other[index] = false
											form.Answers[index].Text = ""
											form.Answers[index].Selected = []string{option.Label}
										}))
									}
									if option.Description != "" {
										ui.Text(option.Description).Style(style.FontSize(11), style.LineHeight(1.5), style.TextColor(style.Palette.TextMuted))
									}
								})
							}
							if q.Multi {
								checkbox(&form.Other[index], "其他回答").OnChange(tap(func() {
									if !form.Other[index] {
										form.Answers[index].Text = ""
									}
								}))
							} else {
								ui.Radio(picked, "__other__", "其他回答").OnChange(tap(func() {
									form.Other[index] = true
									form.Answers[index].Text = ""
									form.Answers[index].Selected = nil
								}))
							}
						})
						ui.Show(live(func() bool { return form.Other[index] }), func() {
							textArea(&form.Answers[index].Text).Lines(2, 5).Placeholder("填写你的回答…").Label(fmt.Sprintf("其他回答 %d", index+1))
							ui.Show(live(func() bool { return utf8.RuneCountInString(form.Answers[index].Text) > 4000 }), func() {
								ui.Text("回答最多 4000 字").Style(style.FontSize(11), style.TextColor(style.Palette.Danger))
							})
						})
						for _, option := range q.Options {
							if option.Preview == "" {
								continue
							}
							ui.Show(live(func() bool { return slices.Contains(form.Answers[index].Selected, option.Label) }), func() {
								var doc markdownDocument
								ui.Column().Key("preview/"+option.Label).Style(style.Padding(10), style.Background(style.Palette.SurfaceHover), style.Radius(6)).Children(func() {
									a.renderSessionMarkdown(&doc, option.Preview, s, "", false)
								})
							})
						}
					})
				}
			})
		})
		ui.Row().Style(style.Gap(8)).Children(func() {
			a.action("跳过问题").Disabled(busy).OnClick(tap(func() {
				if stillCurrent() {
					a.confirmSession(s, value.ID, false, nil)
				}
			}))
			a.primary("提交回答").Disabled(live(func() bool { return busy() || !nativeAnswersComplete(questions, form.Answers) })).OnClick(tap(func() {
				if !stillCurrent() || !nativeAnswersComplete(questions, form.Answers) {
					return
				}
				snapshot := make([]questionAnswer, len(form.Answers))
				for i, answer := range form.Answers {
					snapshot[i] = questionAnswer{Selected: append([]string{}, answer.Selected...), Text: strings.TrimSpace(answer.Text)}
				}
				a.confirmSession(s, value.ID, true, snapshot)
			}))
		})
	})
}

// rejectWithReason declines with the user's reason, which the model receives
// as the tool result so it can try another way.
func (a *preview) rejectWithReason(s *session, id, reason string) {
	if a.Live.Loading["confirm/"+s.RemoteID] {
		return
	}
	s.confirmationAttemptRun, s.confirmationAttemptID, s.confirmationAttempted = s.runID(), id, true
	body := map[string]any{"run_id": s.runID(), "confirmation_id": id, "approved": false, "reason": reason}
	a.operation("confirm/"+s.RemoteID, "POST", sessionPath(s.RemoteID)+"/run/confirm", body, func(any) { a.loadSession(s) })
}

func (a *preview) confirmSession(s *session, id string, approved bool, answers []questionAnswer) {
	if a.Live.Loading["confirm/"+s.RemoteID] {
		return
	}
	s.confirmationAttemptRun, s.confirmationAttemptID, s.confirmationAttempted = s.runID(), id, true
	body := map[string]any{"run_id": s.runID(), "confirmation_id": id, "approved": approved}
	if answers != nil {
		body["answers"] = answers
	}
	a.operation("confirm/"+s.RemoteID, "POST", sessionPath(s.RemoteID)+"/run/confirm", body, func(any) { a.loadSession(s) })
}
