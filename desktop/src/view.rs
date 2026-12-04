use super::{style::*, *};
use gpui_component::menu::{DropdownMenu, PopupMenuItem};
use gpui_component::{ActiveTheme, Disableable, IconName, Sizable, input::Input, text::TextView};

const READER_INSET: f32 = 24.;

fn empty(heading: &str, detail: &str, cx: &App) -> Div {
    column()
        .size_full()
        .justify_center()
        .items_center()
        .gap_2()
        .p_8()
        .child(
            div()
                .text_lg()
                .font_weight(FontWeight::SEMIBOLD)
                .child(heading.to_owned()),
        )
        .child(
            muted(cx)
                .max_w(px(480.))
                .text_center()
                .child(detail.to_owned()),
        )
}

impl Inbox {
    fn pane(&self, window: &mut Window, cx: &mut Context<Self>) -> AnyElement {
        let Some(pr) = self.current() else {
            if let Some(error) = &self.inbox_error {
                return empty("Couldn’t load the inbox", error, cx).into_any_element();
            }
            let (heading, detail) = if self.syncing {
                (
                    "Loading pull requests…",
                    "Checking GitHub for review requests, assignments, mentions, and authored PRs.",
                )
            } else if self.pulls.is_empty() {
                (
                    "Inbox clear",
                    "You have no open pull requests in these queues.",
                )
            } else {
                (
                    "No matching pull requests",
                    "Choose another queue or change the search.",
                )
            };
            return empty(heading, detail, cx).into_any_element();
        };
        let url = pr.url.clone();
        let mut reference = row()
            .min_w_0()
            .flex_1()
            .gap_2()
            .child(icon(IconName::Folder, 15.))
            .child(muted(cx).truncate().child(pr.reference()));
        if let Load::Ready(detail) = &self.detail {
            let (label, tone) = match (detail.draft, detail.state.as_str()) {
                (true, _) => ("Draft", Tone::Neutral),
                (_, "open") => ("Open", Tone::Positive),
                _ => ("Closed", Tone::Negative),
            };
            reference = reference.child(badge(label, tone, cx));
        }
        let header = column()
            .flex_shrink_0()
            .gap_3()
            .px(px(READER_INSET))
            .pt_5()
            .pb_4()
            .child(
                row()
                    .justify_between()
                    .gap_2()
                    .text_color(secondary(cx))
                    .child(reference)
                    .child(
                        button("github", "GitHub", Emphasis::Quiet, cx)
                            .small()
                            .icon(IconName::ExternalLink)
                            .on_click(move |_, _, cx| cx.open_url(&url)),
                    ),
            )
            .child(title().child(pr.title.clone()))
            .child(
                row()
                    .gap_2()
                    .child(icon(IconName::CircleUser, 15.))
                    .child(muted(cx).child(format!("@{}", pr.author)))
                    .child(muted(cx).child("·"))
                    .child(muted(cx).child(format!(
                        "Updated {}",
                        pr.updated_at.get(..10).unwrap_or(&pr.updated_at)
                    ))),
            );
        let pane = column().flex_1().h_full().child(header);
        let detail = match &self.detail {
            Load::Ready(detail) => detail,
            Load::Failed(error) => {
                return pane
                    .child(empty("Couldn’t load this pull request", error, cx))
                    .into_any_element();
            }
            _ => {
                return pane
                    .child(muted(cx).p_5().child("Loading review details…"))
                    .into_any_element();
            }
        };
        let mut tabs = row().px_5().gap_2().border_b_1().border_color(line(cx));
        for (tab, label) in [
            (Tab::Overview, "Overview".to_string()),
            (Tab::Files, format!("Files ({})", detail.changed_files)),
            (Tab::Checks, "Checks".to_string()),
        ] {
            let active = tab == self.tab;
            tabs = tabs.child(
                div()
                    .pb_1()
                    .border_b_2()
                    .border_color(if active {
                        Tone::Accent.ink(cx)
                    } else {
                        transparent_black()
                    })
                    .child(
                        button(("tab", tab as usize), label, Emphasis::Quiet, cx)
                            .small()
                            .on_click(cx.listener(move |this, _, _, cx| this.show_tab(tab, cx))),
                    ),
            );
        }
        let content = match self.tab {
            Tab::Overview => self.overview(detail, window, cx).into_any_element(),
            Tab::Files => self.file_list(cx).into_any_element(),
            Tab::Checks => self.checks(detail, cx).into_any_element(),
        };

        pane.child(tabs)
            .child(
                div()
                    .id(("content", (self.generation * 3 + self.tab as u64)))
                    .flex_1()
                    .min_h_0()
                    .overflow_y_scroll()
                    .px(px(READER_INSET))
                    .py_5()
                    .child(div().w_full().child(content).with_animation(
                        ("reveal", self.generation * 3 + self.tab as u64),
                        reveal(),
                        |d, t| d.opacity(0.55 + 0.45 * t),
                    )),
            )
            .child(self.actions(detail, pr, cx))
            .into_any_element()
    }

    fn overview(&self, detail: &Detail, window: &mut Window, cx: &mut Context<Self>) -> Div {
        let viewport = window.viewport_size().width;
        let width = Layout::for_width(viewport).reader_width(viewport);
        let mut metrics = div()
            .flex()
            .w(width - px(2. * READER_INSET))
            .border_1()
            .border_color(line(cx))
            .rounded_lg()
            .bg(subtle_surface(cx));
        for (i, (label, value, tone)) in [
            ("Files", detail.changed_files.to_string(), Tone::Neutral),
            (
                "Additions",
                format!("+{}", detail.additions),
                Tone::Positive,
            ),
            (
                "Deletions",
                format!("−{}", detail.deletions),
                Tone::Negative,
            ),
        ]
        .into_iter()
        .enumerate()
        {
            metrics = metrics.child(
                column()
                    .flex_1()
                    .px_3()
                    .py_3()
                    .gap_1()
                    .when(i > 0, |d| d.border_l_1().border_color(line(cx)))
                    .child(muted(cx).text_xs().whitespace_nowrap().child(label))
                    .child(metric_value(value, tone.ink(cx))),
            );
        }
        let ci = check_tone(&detail.ci.state);
        let mut overview = column()
            .w_full()
            .gap_4()
            .child(metrics)
            .child(
                column()
                    .gap_2()
                    .child(
                        row()
                            .items_start()
                            .gap_2()
                            .child(muted(cx).w(px(58.)).flex_shrink_0().child("Branch"))
                            .child(
                                div()
                                    .min_w_0()
                                    .flex_1()
                                    .text_size(px(12.))
                                    .font_family(cx.theme().mono_font_family.clone())
                                    .child(format!("{}  →  {}", detail.head_ref, detail.base_ref)),
                            ),
                    )
                    .child(
                        row()
                            .gap_2()
                            .child(muted(cx).w(px(58.)).flex_shrink_0().child("Checks"))
                            .child(
                                muted(cx)
                                    .flex_1()
                                    .text_color(ci.ink(cx))
                                    .child(detail.ci.summary.clone()),
                            ),
                    ),
            )
            .child(div().h(px(1.)).w_full().bg(line(cx)))
            .child(
                div()
                    .text_lg()
                    .font_weight(FontWeight::SEMIBOLD)
                    .child("Description"),
            );
        if detail.body.trim().is_empty() {
            return overview.child(muted(cx).child("No description provided."));
        }
        overview = overview.child(
            TextView::html(
                ("description", self.generation),
                detail.description_html.clone(),
                window,
                cx,
            )
            .selectable(true),
        );
        overview
    }

    fn checks(&self, detail: &Detail, cx: &App) -> Div {
        let mut list = column().gap_2().child(
            div()
                .font_weight(FontWeight::SEMIBOLD)
                .child(detail.ci.summary.clone()),
        );
        for check in detail.ci.checks.iter().flatten() {
            let status = if check.conclusion.is_empty() {
                &check.status
            } else {
                &check.conclusion
            };
            list = list.child(
                row()
                    .justify_between()
                    .gap_3()
                    .py_2()
                    .border_b_1()
                    .border_color(line(cx))
                    .child(div().flex_1().child(check.name.clone()))
                    .child(badge(status.clone(), check_tone(status), cx)),
            );
        }
        list
    }

    fn file_list(&self, cx: &mut Context<Self>) -> Div {
        let files = match &self.files {
            Load::Failed(err) => {
                return column().gap_2().child(err.clone()).child(
                    button("retry-files", "Retry files", Emphasis::Secondary, cx)
                        .on_click(cx.listener(|this, _, _, cx| this.show_tab(Tab::Files, cx))),
                );
            }
            Load::Ready(files) => files,
            _ => return column().child("Loading changed files…"),
        };
        if files.is_empty() {
            return column().child("No changed files.");
        }
        let mut list = column().gap_2();
        for (i, file) in files.iter().enumerate() {
            let open = self.expanded == Some(i);
            let toggle = button(
                ("file", i),
                if open { "Hide patch" } else { "Show patch" },
                Emphasis::Secondary,
                cx,
            )
            .small()
            .on_click(cx.listener(move |this, _, _, cx| {
                this.expanded = (!open).then_some(i);
                cx.notify();
            }));
            let mut item = column()
                .gap_2()
                .p_3()
                .border_1()
                .border_color(line(cx))
                .rounded_md()
                .child(
                    row()
                        .justify_between()
                        .gap_2()
                        .child(
                            column()
                                .flex_1()
                                .child(
                                    div()
                                        .font_weight(FontWeight::SEMIBOLD)
                                        .child(file.filename.clone()),
                                )
                                .child(muted(cx).child(format!(
                                    "{}    +{}   −{}",
                                    file.status, file.additions, file.deletions
                                ))),
                        )
                        .child(toggle),
                );
            if open {
                let patch = if file.patch.is_empty() {
                    "GitHub did not supply a patch for this file."
                } else {
                    &file.patch
                };
                item = item.child(
                    div()
                        .id(("patch", i))
                        .overflow_x_scroll()
                        .bg(subtle_surface(cx))
                        .p_3()
                        .font_family(cx.theme().mono_font_family.clone())
                        .text_xs()
                        .whitespace_nowrap()
                        .child(diff_text(patch, cx)),
                );
            }
            list = list.child(item);
        }
        list
    }

    fn actions(&self, detail: &Detail, pr: &Pull, cx: &mut Context<Self>) -> Div {
        let footer = column()
            .flex_shrink_0()
            .border_t_1()
            .border_color(line(cx))
            .p_3()
            .gap_2();
        let Some(action) = self.compose else {
            let inactive = self.syncing || detail.state != "open";
            let own = pr.reasons.contains(&Reason::Authored);
            let draft = detail.draft;
            let target = pr.id;
            let view = cx.weak_entity();
            let mut buttons = row().gap_2().flex_wrap();
            for (action, emphasis) in [
                (Action::Comment, Emphasis::Primary),
                (Action::Approve, Emphasis::Secondary),
            ] {
                buttons = buttons.child(
                    button(action.label(), action.label(), emphasis, cx)
                        .small()
                        .disabled(inactive || (action == Action::Approve && (own || draft)))
                        .on_click(
                            cx.listener(move |this, _, window, cx| this.begin(action, window, cx)),
                        ),
                );
            }
            let more = button("more", "More actions", Emphasis::Quiet, cx)
                .small()
                .icon(IconName::ChevronDown)
                .disabled(inactive)
                .dropdown_menu_with_anchor(Corner::BottomLeft, move |mut menu, _, _| {
                    for action in [Action::Changes, Action::Merge, Action::Close] {
                        if action == Action::Close {
                            menu = menu.separator();
                        }
                        let view = view.clone();
                        menu = menu.item(
                            PopupMenuItem::new(action.label())
                                .disabled(
                                    (action == Action::Changes && own)
                                        || (action == Action::Merge && draft),
                                )
                                .on_click(move |_, window, cx| {
                                    let _ = view.update(cx, |this, cx| {
                                        if this.current().is_some_and(|pr| pr.id == target) {
                                            this.begin(action, window, cx);
                                        }
                                    });
                                }),
                        );
                    }
                    menu
                });
            return footer.child(buttons.child(more));
        };
        let disabled = self.sending
            || (action.needs_text() && self.message.read(cx).value().trim().is_empty());
        footer
            .child(div().font_weight(FontWeight::SEMIBOLD).child(format!(
                "{} · {}",
                action.label(),
                pr.reference()
            )))
            .when(action == Action::Merge, |p| {
                p.child(muted(cx).child(format!(
                    "Squash the reviewed changes into {}.",
                    detail.base_ref
                )))
            })
            .when(action == Action::Close, |p| {
                p.child(muted(cx).child("Close this pull request without merging its changes."))
            })
            .when(action.accepts_text(), |p| {
                p.child(Input::new(&self.message).disabled(self.sending))
            })
            .child(
                row()
                    .gap_2()
                    .justify_end()
                    .child(
                        button("cancel", "Cancel", Emphasis::Secondary, cx)
                            .small()
                            .disabled(self.sending)
                            .on_click(cx.listener(|this, _, window, cx| {
                                this.compose = None;
                                this.feedback = None;
                                window.focus(&this.focus);
                                cx.notify();
                            })),
                    )
                    .child(
                        button(
                            "submit",
                            if self.sending {
                                "Submitting…"
                            } else {
                                action.label()
                            },
                            if matches!(action, Action::Close | Action::Merge) {
                                Emphasis::Destructive
                            } else {
                                Emphasis::Primary
                            },
                            cx,
                        )
                        .small()
                        .disabled(disabled)
                        .on_click(cx.listener(|this, _, _, cx| this.submit(cx))),
                    ),
            )
    }
}

impl Render for Inbox {
    fn render(&mut self, window: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let layout = Layout::for_width(window.viewport_size().width);
        column()
            .size_full()
            .bg(paper(cx))
            .text_color(ink(cx))
            .track_focus(&self.focus)
            .key_context("Inbox")
            .on_action(cx.listener(|this, _: &Refresh, _, cx| this.refresh(cx)))
            .on_action(cx.listener(|this, _: &FindPull, window, cx| {
                if this.compose.is_none() {
                    this.search.update(cx, |s, cx| s.focus(window, cx));
                }
            }))
            .on_action(cx.listener(|this, _: &NextPull, _, cx| this.step(1, cx)))
            .on_action(cx.listener(|this, _: &PreviousPull, _, cx| this.step(-1, cx)))
            .child(self.masthead(window, cx))
            .when(layout == Layout::Compact, |d| {
                d.child(self.queues(layout, cx))
            })
            .when_some(
                self.inbox_error.as_ref().filter(|_| !self.pulls.is_empty()),
                |d, e| d.child(div().px_4().py_2().child(format!("Refresh failed. {e}"))),
            )
            .when_some(self.update_notice.clone(), |d, status| {
                d.child(div().px_4().py_2().bg(cx.theme().muted).child(status))
            })
            .when_some(self.feedback.clone(), |d, status| {
                d.child(div().px_4().py_2().bg(cx.theme().muted).child(status))
            })
            .child(
                div()
                    .flex()
                    .flex_1()
                    .min_h_0()
                    .when(layout == Layout::Wide, |d| d.child(self.queues(layout, cx)))
                    .child(self.sidebar(layout.list_width(), cx))
                    .child(self.pane(window, cx)),
            )
    }
}

fn check_tone(status: &str) -> Tone {
    match status {
        "success" => Tone::Positive,
        "failure" | "error" | "timed_out" | "cancelled" | "action_required" | "startup_failure" => {
            Tone::Negative
        }
        "pending" | "queued" | "in_progress" => Tone::Warning,
        _ => Tone::Neutral,
    }
}

fn diff_text(patch: &str, cx: &App) -> StyledText {
    // GPUI highlight ranges are byte offsets, including for non-ASCII source.
    let mut offset = 0;
    let mut highlights = Vec::new();
    for line in patch.split_inclusive('\n') {
        let start = offset;
        offset += line.len();
        let tone = match line.as_bytes().first() {
            Some(b'+') => Tone::Positive,
            Some(b'-') => Tone::Negative,
            Some(b'@') => Tone::Accent,
            _ => continue,
        };
        highlights.push((
            start..offset,
            HighlightStyle {
                color: Some(tone.ink(cx)),
                ..Default::default()
            },
        ));
    }
    StyledText::new(patch.to_owned()).with_highlights(highlights)
}

fn metric_value(value: String, color: Hsla) -> Div {
    div()
        .whitespace_nowrap()
        .text_xl()
        .font_weight(FontWeight::SEMIBOLD)
        .text_color(color)
        .child(value)
}

#[cfg(test)]
mod layout_tests {
    use super::metric_value;
    use gpui::{Styled, WhiteSpace, black};

    #[test]
    fn keeps_diff_counts_on_one_line() {
        let mut value = metric_value("+516".into(), black());
        assert_eq!(
            value.style().text.as_ref().and_then(|s| s.white_space),
            Some(WhiteSpace::Nowrap)
        );
    }
}
