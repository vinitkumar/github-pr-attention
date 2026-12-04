mod github;
mod navigation;
mod style;
mod view;

use github::{Action, Detail, File, Pull, Reason};
use gpui::{prelude::*, *};
use gpui_component::{
    Root, Theme,
    input::{InputEvent, InputState},
};

actions!(attention, [Quit, Refresh, FindPull, NextPull, PreviousPull]);

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
enum Tab {
    Overview,
    Files,
    Checks,
}

enum Load<T> {
    Idle,
    Loading,
    Ready(T),
    Failed(String),
}

struct Inbox {
    pulls: Vec<Pull>,
    visible: Vec<usize>,
    reason: Option<Reason>,
    selected: Option<usize>,
    search: Entity<InputState>,
    message: Entity<InputState>,
    filter: String,
    list_scroll: UniformListScrollHandle,
    focus: FocusHandle,
    syncing: bool,
    inbox_error: Option<String>,
    update_notice: Option<String>,
    detail: Load<Detail>,
    files: Load<Vec<File>>,
    expanded: Option<usize>,
    generation: u64,
    tab: Tab,
    compose: Option<Action>,
    sending: bool,
    feedback: Option<String>,
}

impl Inbox {
    fn new(window: &mut Window, cx: &mut Context<Self>) -> Self {
        let search = cx.new(|cx| InputState::new(window, cx).placeholder("Filter pull requests…"));
        let message = cx.new(|cx| {
            InputState::new(window, cx)
                .multi_line(true)
                .rows(3)
                .placeholder("Write your review…")
        });
        cx.subscribe(&search, |this, input, event, cx| {
            if matches!(event, InputEvent::Change) {
                this.filter = input.read(cx).value().to_lowercase();
                this.refilter(cx);
            }
        })
        .detach();
        cx.subscribe(&message, |_, _, _: &InputEvent, cx| cx.notify())
            .detach();
        let focus = cx.focus_handle();
        window.focus(&focus);
        let mut inbox = Self {
            pulls: vec![],
            visible: vec![],
            selected: None,
            reason: None,
            filter: String::new(),
            search,
            message,
            list_scroll: UniformListScrollHandle::new(),
            focus,
            syncing: false,
            inbox_error: None,
            update_notice: None,
            detail: Load::Idle,
            files: Load::Idle,
            expanded: None,
            generation: 0,
            tab: Tab::Overview,
            compose: None,
            sending: false,
            feedback: None,
        };
        inbox.refresh(cx);
        Self::background(cx, github::auto_update, |this, result, _| {
            this.update_notice = match result {
                Ok(tag) if tag.is_empty() => None,
                Ok(tag) => Some(format!("Installed {tag}. Reopen PR Attention to use it.")),
                Err(error) => Some(format!("Update failed: {error}")),
            };
        });
        inbox
    }

    // Only completion handlers touch GPUI state. Dropping the window discards results.
    fn background<T: Send + 'static>(
        cx: &mut Context<Self>,
        work: impl FnOnce() -> T + Send + 'static,
        finish: impl FnOnce(&mut Self, T, &mut Context<Self>) + 'static,
    ) {
        let task = cx.background_executor().spawn(async move { work() });
        cx.spawn(async move |this, cx| {
            let result = task.await;
            let _ = this.update(cx, |this, cx| {
                finish(this, result, cx);
                cx.notify();
            });
        })
        .detach();
    }

    fn refresh(&mut self, cx: &mut Context<Self>) {
        if self.syncing || self.compose.is_some() {
            return;
        }
        self.syncing = true;
        self.inbox_error = None;
        cx.notify();
        Self::background(cx, github::inbox, |this, result, cx| {
            this.syncing = false;
            match result {
                Err(error) => this.inbox_error = Some(error),
                Ok(pulls) => {
                    let id = this.current().map(|pr| pr.id);
                    this.pulls = pulls;
                    this.selected = None;
                    this.detail = Load::Idle;
                    this.files = Load::Idle;
                    this.generation += 1;
                    this.rebuild_visible();
                    let rows = this.visible.iter().map(|&i| (i, this.pulls[i].id));
                    let (next, tab) = refreshed_selection(rows, id, this.tab);
                    this.select(next, cx);
                    this.show_tab(tab, cx);
                }
            }
        });
    }

    fn current(&self) -> Option<&Pull> {
        self.selected.and_then(|i| self.pulls.get(i))
    }

    fn rebuild_visible(&mut self) {
        self.visible = self
            .pulls
            .iter()
            .enumerate()
            .filter_map(|(i, pr)| pr.matches(self.reason, &self.filter).then_some(i))
            .collect();
    }

    fn refilter(&mut self, cx: &mut Context<Self>) {
        self.rebuild_visible();
        let next = self
            .selected
            .filter(|i| self.visible.contains(i))
            .or(self.visible.first().copied());
        self.select(next, cx);
        cx.notify();
    }

    fn step(&mut self, delta: isize, cx: &mut Context<Self>) {
        if self.compose.is_some() || self.visible.is_empty() {
            return;
        }
        let pos = self
            .visible
            .iter()
            .position(|i| Some(*i) == self.selected)
            .unwrap_or(0);
        let pos = pos.saturating_add_signed(delta).min(self.visible.len() - 1);
        self.select(Some(self.visible[pos]), cx);
    }

    fn select(&mut self, index: Option<usize>, cx: &mut Context<Self>) {
        if self.compose.is_some() || self.selected == index {
            return;
        }
        self.selected = index;
        self.files = Load::Idle;
        self.detail = Load::Idle;
        self.tab = Tab::Overview;
        self.expanded = None;
        self.generation += 1;
        let generation = self.generation;
        cx.notify();
        let Some(pr) = self.current().cloned() else {
            return;
        };
        if let Some(pos) = self.visible.iter().position(|i| Some(*i) == index) {
            self.list_scroll.scroll_to_item(pos, ScrollStrategy::Top);
        }
        self.detail = Load::Loading;
        Self::background(
            cx,
            move || github::detail(&pr),
            move |this, result, _| {
                if this.generation == generation {
                    this.detail = result.map_or_else(Load::Failed, Load::Ready);
                }
            },
        );
    }

    fn show_tab(&mut self, tab: Tab, cx: &mut Context<Self>) {
        self.tab = tab;
        cx.notify();
        if tab != Tab::Files || matches!(self.files, Load::Loading | Load::Ready(_)) {
            return;
        }
        let Some(pr) = self.current().cloned() else {
            return;
        };
        let generation = self.generation;
        self.files = Load::Loading;
        Self::background(
            cx,
            move || github::files(&pr),
            move |this, result, _| {
                if this.generation == generation {
                    this.files = result.map_or_else(Load::Failed, Load::Ready);
                }
            },
        );
    }

    fn begin(&mut self, action: Action, window: &mut Window, cx: &mut Context<Self>) {
        if self.syncing || self.compose.is_some() {
            return;
        }
        self.compose = Some(action);
        self.feedback = None;
        self.message.update(cx, |input, cx| {
            input.set_value("", window, cx);
            if action.accepts_text() {
                input.focus(window, cx);
            }
        });
        cx.notify();
    }

    fn submit(&mut self, cx: &mut Context<Self>) {
        let (Some(action), Some(pr), Load::Ready(detail)) =
            (self.compose, self.current().cloned(), &self.detail)
        else {
            return;
        };
        let body = self.message.read(cx).value().trim().to_owned();
        if self.sending || (action.needs_text() && body.is_empty()) {
            return;
        }
        self.sending = true;
        self.feedback = None;
        let head = detail.head_sha.clone();
        let reference = pr.reference();
        cx.notify();
        Self::background(
            cx,
            move || github::submit(&pr, action, &body, &head),
            move |this, result, cx| {
                this.sending = false;
                match result {
                    Err(error) => this.feedback = Some(error),
                    Ok(()) => {
                        this.compose = None;
                        this.feedback =
                            Some(format!("{} completed for {reference}.", action.label()));
                        if matches!(action, Action::Close | Action::Merge) {
                            if let Some(i) = this.selected.take() {
                                this.pulls.remove(i);
                            }
                            this.detail = Load::Idle;
                            this.refilter(cx);
                        }
                        this.refresh(cx);
                    }
                }
            },
        );
    }
}

fn main() {
    Application::new()
        .with_assets(gpui_component_assets::Assets)
        .run(|cx| {
            gpui_component::init(cx);
            cx.bind_keys([
                KeyBinding::new("secondary-q", Quit, None),
                KeyBinding::new("secondary-r", Refresh, Some("Inbox")),
                KeyBinding::new("secondary-f", FindPull, Some("Inbox")),
                KeyBinding::new("alt-down", NextPull, Some("Inbox")),
                KeyBinding::new("alt-up", PreviousPull, Some("Inbox")),
            ]);
            cx.on_action(|_: &Quit, cx| cx.quit());
            cx.set_menus(vec![Menu {
                name: "PR Attention".into(),
                items: vec![MenuItem::action("Quit PR Attention", Quit)],
            }]);
            cx.on_window_closed(|cx| {
                if cx.windows().is_empty() {
                    cx.quit();
                }
            })
            .detach();
            let bounds = Bounds::centered(None, size(px(1150.), px(760.)), cx);
            cx.open_window(
                WindowOptions {
                    titlebar: Some(TitlebarOptions {
                        title: Some("PR Attention".into()),
                        ..Default::default()
                    }),
                    // The GPUI root draws the border when the compositor grants client decorations.
                    #[cfg(target_os = "linux")]
                    window_decorations: Some(WindowDecorations::Client),
                    window_bounds: Some(WindowBounds::Windowed(bounds)),
                    window_min_size: Some(size(px(820.), px(540.))),
                    ..Default::default()
                },
                |window, cx| {
                    Theme::sync_system_appearance(Some(window), cx);
                    window
                        .observe_window_appearance(|window, cx| {
                            Theme::sync_system_appearance(Some(window), cx);
                        })
                        .detach();
                    let view = cx.new(|cx| Inbox::new(window, cx));
                    cx.new(|cx| Root::new(view, window, cx))
                },
            )
            .expect("open PR Attention window");
            cx.activate(true);
        });
}

fn refreshed_selection(
    rows: impl Iterator<Item = (usize, u64)>,
    previous: Option<u64>,
    tab: Tab,
) -> (Option<usize>, Tab) {
    let mut first = None;
    for (index, id) in rows {
        first.get_or_insert(index);
        if Some(id) == previous {
            return (Some(index), tab);
        }
    }
    (first, Tab::Overview)
}

#[cfg(test)]
mod navigation_tests {
    use super::{Tab, refreshed_selection};
    #[test]
    fn refresh_preserves_reader_tab() {
        let rows = [(2, 71), (0, 42)];
        assert_eq!(
            refreshed_selection(rows.into_iter(), Some(42), Tab::Files),
            (Some(0), Tab::Files)
        );
        assert_eq!(
            refreshed_selection(rows.into_iter(), Some(99), Tab::Checks),
            (Some(2), Tab::Overview)
        );
    }
}
