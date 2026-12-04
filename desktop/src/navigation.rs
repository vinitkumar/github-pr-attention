use super::{github::*, style::*, *};
use gpui_component::{
    Disableable, IconName,
    button::{Button, ButtonCustomVariant, ButtonVariants},
    input::Input,
};

fn queue_icon(reason: Option<Reason>) -> IconName {
    match reason {
        None => IconName::Inbox,
        Some(Reason::Review) => IconName::Eye,
        Some(Reason::Assigned) => IconName::CircleUser,
        Some(Reason::Mentioned) => IconName::Bell,
        Some(Reason::Authored) => IconName::BookOpen,
    }
}

fn reason_tone(reason: Reason) -> Tone {
    match reason {
        Reason::Review => Tone::Accent,
        Reason::Assigned => Tone::Info,
        Reason::Mentioned => Tone::Warning,
        Reason::Authored => Tone::Neutral,
    }
}

impl Inbox {
    pub(super) fn masthead(&self, window: &Window, cx: &mut Context<Self>) -> AnyElement {
        let linux = cfg!(target_os = "linux");
        let client_frame = linux
            && matches!(window.window_decorations(), Decorations::Client { .. })
            && !window.is_fullscreen();
        let mark = row()
            .justify_center()
            .size(px(32.))
            .rounded_lg()
            .bg(linear_gradient(
                135.,
                linear_color_stop(rgb(0x8566ff), 0.),
                linear_color_stop(rgb(0x5140be), 1.),
            ))
            .text_color(white())
            .child(icon(IconName::Inbox, 19.));
        let header = row()
            .w_full()
            .h(px(64.))
            .flex_shrink_0()
            .px_5()
            .justify_between()
            .bg(paper(cx))
            .border_b_1()
            .border_color(line(cx))
            .child(
                row()
                    .flex_1()
                    .h_full()
                    // Some window managers omit their frame even in server-decorated mode.
                    .when(linux && !client_frame, |d| {
                        d.on_mouse_down(MouseButton::Left, |_, window, _| {
                            window.start_window_move()
                        })
                    })
                    .gap_3()
                    .child(mark)
                    .child(
                        div()
                            .text_lg()
                            .font_weight(FontWeight::BOLD)
                            .child("PR Attention"),
                    )
                    .child(muted(cx).child("/"))
                    .child(muted(cx).child("Review inbox")),
            )
            .child(
                button(
                    "refresh",
                    if self.syncing {
                        "Refreshing…"
                    } else {
                        "Refresh"
                    },
                    Emphasis::Secondary,
                    cx,
                )
                .icon(if self.syncing {
                    IconName::LoaderCircle
                } else {
                    IconName::Redo
                })
                .disabled(self.syncing || self.compose.is_some())
                .on_click(cx.listener(|this, _, _, cx| this.refresh(cx))),
            );
        if client_frame {
            return gpui_component::TitleBar::new()
                .h(px(64.))
                .pl_0()
                .child(header)
                .into_any_element();
        }
        header.into_any_element()
    }

    pub(super) fn queues(&self, layout: Layout, cx: &mut Context<Self>) -> Div {
        let wide = layout == Layout::Wide;
        let mut items = if wide {
            column().gap_1()
        } else {
            row().gap_1().flex_wrap()
        };
        for reason in std::iter::once(None).chain(Reason::ALL.map(Some)) {
            let label = reason.map_or("All requests", Reason::label);
            let count = reason.map_or(self.pulls.len(), |r| {
                self.pulls
                    .iter()
                    .filter(|pr| pr.reasons.contains(&r))
                    .count()
            });
            let selected = self.reason == reason;
            let tone = if selected {
                Tone::Accent
            } else {
                Tone::Neutral
            };
            let mut variant = ButtonCustomVariant::new(cx)
                .foreground(tone.ink(cx))
                .hover(tone.surface(cx))
                .active(tone.surface(cx));
            if selected {
                variant = variant.color(tone.surface(cx));
            }
            let item = row()
                .gap_2()
                .when(wide, |d| d.w(px(RAIL_WIDTH - 38.)))
                .child(icon(queue_icon(reason), 15.))
                .child(
                    div()
                        .when(wide, |d| d.flex_1())
                        .text_size(px(13.))
                        .font_weight(FontWeight::MEDIUM)
                        .child(label),
                )
                .child(
                    div()
                        .text_xs()
                        .font_weight(FontWeight::SEMIBOLD)
                        .child(count.to_string()),
                );
            items = items.child(
                Button::new(label)
                    .compact()
                    .custom(variant)
                    .child(item)
                    .when(wide, |b| b.w_full())
                    .disabled(self.compose.is_some())
                    .on_click(cx.listener(move |this, _, _, cx| {
                        this.reason = reason;
                        this.refilter(cx);
                    })),
            );
        }
        if !wide {
            return items
                .px_3()
                .py_2()
                .bg(subtle_surface(cx))
                .border_b_1()
                .border_color(line(cx));
        }
        column()
            .w(px(RAIL_WIDTH))
            .flex_shrink_0()
            .h_full()
            .bg(subtle_surface(cx))
            .border_r_1()
            .border_color(line(cx))
            .px_2()
            .py_4()
            .gap_2()
            .child(
                muted(cx)
                    .px_3()
                    .pb_1()
                    .text_xs()
                    .font_weight(FontWeight::SEMIBOLD)
                    .child("Queues"),
            )
            .child(items)
            .child(div().flex_1())
            .child(
                column()
                    .gap_2()
                    .mx_2()
                    .pt_3()
                    .border_t_1()
                    .border_color(line(cx))
                    .child(shortcut(
                        "Find pull request",
                        if cfg!(target_os = "macos") {
                            "⌘ F"
                        } else {
                            "Ctrl F"
                        },
                        cx,
                    ))
                    .child(shortcut(
                        "Move selection",
                        if cfg!(target_os = "macos") {
                            "⌥ ↑ ↓"
                        } else {
                            "Alt ↑ ↓"
                        },
                        cx,
                    )),
            )
    }

    pub(super) fn sidebar(&self, width: f32, cx: &mut Context<Self>) -> Div {
        let rows = self.visible.len();
        let pane = column()
            .w(px(width))
            .flex_shrink_0()
            .h_full()
            .bg(paper(cx))
            .border_r_1()
            .border_color(line(cx))
            .child(
                column()
                    .gap_3()
                    .px_4()
                    .py_4()
                    .border_b_1()
                    .border_color(line(cx))
                    .child(
                        row()
                            .gap_2()
                            .child(
                                div()
                                    .text_lg()
                                    .font_weight(FontWeight::SEMIBOLD)
                                    .child(self.reason.map_or("All requests", Reason::label)),
                            )
                            .child(badge(rows.to_string(), Tone::Neutral, cx)),
                    )
                    .child(
                        Input::new(&self.search)
                            .prefix(icon(IconName::Search, 15.))
                            .cleanable(true)
                            .disabled(self.compose.is_some()),
                    ),
            );
        if rows == 0 {
            return pane.child(muted(cx).p_4().child(if self.syncing {
                "Loading inbox…"
            } else if self.inbox_error.is_some() {
                "Inbox unavailable"
            } else {
                "No pull requests"
            }));
        }
        pane.child(
            uniform_list(
                "queue",
                rows,
                cx.processor(|this, range: std::ops::Range<usize>, _, cx| {
                    range
                        .map(|pos| {
                            let i = this.visible[pos];
                            let pr = &this.pulls[i];
                            let selected = this.selected == Some(i);
                            let tags = pr
                                .reasons
                                .iter()
                                .map(|r| badge(r.label(), reason_tone(*r), cx));
                            column()
                                .id(("pull", pr.id))
                                .w_full()
                                .h(px(106.))
                                .cursor_pointer()
                                .border_b_1()
                                .border_color(line(cx))
                                .child(
                                    column()
                                        .size_full()
                                        .justify_center()
                                        .px_4()
                                        .gap_1p5()
                                        .border_l_2()
                                        .border_color(if selected {
                                            Tone::Accent.ink(cx)
                                        } else {
                                            transparent_black()
                                        })
                                        .when(selected, |d| d.bg(color(cx, 0xf5f2ff, 0x26233b)))
                                        .when(!selected, |d| d.hover(|s| s.bg(subtle_surface(cx))))
                                        .child(
                                            row()
                                                .gap_2()
                                                .justify_between()
                                                .child(
                                                    muted(cx)
                                                        .flex_1()
                                                        .text_xs()
                                                        .truncate()
                                                        .child(format!("{}/{}", pr.owner, pr.repo)),
                                                )
                                                .child(
                                                    muted(cx)
                                                        .text_xs()
                                                        .child(format!("#{}", pr.number)),
                                                ),
                                        )
                                        .child(
                                            div()
                                                .line_clamp(2)
                                                .line_height(px(17.))
                                                .text_size(px(14.))
                                                .font_weight(FontWeight::SEMIBOLD)
                                                .child(pr.title.clone()),
                                        )
                                        .child(row().gap_1().overflow_hidden().children(tags)),
                                )
                                .on_click(cx.listener(move |this, _, window, cx| {
                                    if this.compose.is_none() {
                                        window.focus(&this.focus);
                                        this.select(Some(i), cx);
                                    }
                                }))
                        })
                        .collect()
                }),
            )
            .track_scroll(self.list_scroll.clone())
            .flex_1()
            .min_h_0(),
        )
    }
}

fn shortcut(label: &'static str, keys: &'static str, cx: &App) -> Div {
    row()
        .justify_between()
        .child(muted(cx).text_xs().child(label))
        .child(
            div()
                .rounded_sm()
                .px_1()
                .border_1()
                .border_color(line(cx))
                .bg(paper(cx))
                .text_xs()
                .text_color(secondary(cx))
                .child(keys),
        )
}
