//! Semantic surfaces and controls shared by the inbox, inspector, and review form.
use gpui::{prelude::*, *};
use gpui_component::{ActiveTheme, Icon, IconName, Sizable, button::*};
use std::time::Duration;

pub(super) const RAIL_WIDTH: f32 = 186.;
pub(super) const WIDE_LAYOUT: f32 = 1040.;

#[derive(Clone, Copy, PartialEq, Eq)]
pub(super) enum Layout {
    Wide,
    Compact,
}

impl Layout {
    pub(super) fn for_width(width: Pixels) -> Self {
        if width >= px(WIDE_LAYOUT) {
            Self::Wide
        } else {
            Self::Compact
        }
    }

    pub(super) fn list_width(self) -> f32 {
        match self {
            Self::Wide => 310.,
            Self::Compact => 270.,
        }
    }

    pub(super) fn reader_width(self, viewport: Pixels) -> Pixels {
        let rail = if self == Self::Wide { RAIL_WIDTH } else { 0. };
        viewport - px(rail + self.list_width())
    }
}

#[derive(Clone, Copy)]
pub(super) enum Tone {
    Neutral,
    Accent,
    Positive,
    Warning,
    Negative,
    Info,
}

pub(super) fn color(cx: &App, light: u32, dark: u32) -> Hsla {
    rgb(if cx.theme().is_dark() { dark } else { light }).into()
}

impl Tone {
    pub(super) fn ink(self, cx: &App) -> Hsla {
        let (light, dark) = match self {
            Self::Neutral => (0x425466, 0xbac7da),
            Self::Accent => (0x5337b8, 0xc7b8ff),
            Self::Positive => (0x07664b, 0x7ce0ba),
            Self::Warning => (0x895400, 0xffce80),
            Self::Negative => (0xad2546, 0xffaabc),
            Self::Info => (0x146298, 0x8cd2ff),
        };
        color(cx, light, dark)
    }

    pub(super) fn surface(self, cx: &App) -> Hsla {
        let (light, dark) = match self {
            Self::Neutral => (0xeef2f6, 0x273447),
            Self::Accent => (0xeeeafa, 0x362d54),
            Self::Positive => (0xdef6eb, 0x183c33),
            Self::Warning => (0xffefd4, 0x44351f),
            Self::Negative => (0xffe6ec, 0x462736),
            Self::Info => (0xe2f1fd, 0x223a51),
        };
        color(cx, light, dark)
    }
}

pub(super) fn paper(cx: &App) -> Hsla {
    color(cx, 0xffffff, 0x162031)
}
pub(super) fn subtle_surface(cx: &App) -> Hsla {
    color(cx, 0xf7f9fc, 0x101927)
}
pub(super) fn line(cx: &App) -> Hsla {
    color(cx, 0xdfe5ed, 0x324052)
}
pub(super) fn ink(cx: &App) -> Hsla {
    color(cx, 0x182d47, 0xe8eef8)
}
pub(super) fn secondary(cx: &App) -> Hsla {
    color(cx, 0x526579, 0xa9bbcf)
}

pub(super) fn row() -> Div {
    div().flex().items_center()
}
pub(super) fn column() -> Div {
    div().flex().flex_col().min_h_0().min_w_0()
}
pub(super) fn muted(cx: &App) -> Div {
    div().text_sm().text_color(secondary(cx))
}
pub(super) fn title() -> Div {
    div()
        .text_size(px(25.))
        .line_height(px(31.))
        .font_weight(FontWeight::SEMIBOLD)
}
pub(super) fn icon(name: IconName, size: f32) -> Icon {
    Icon::new(name).with_size(px(size))
}

pub(super) fn badge(label: impl Into<SharedString>, tone: Tone, cx: &App) -> Div {
    row()
        .flex_shrink_0()
        .rounded_md()
        .px_1p5()
        .py(px(1.))
        .text_size(px(11.))
        .line_height(px(16.))
        .font_weight(FontWeight::MEDIUM)
        .bg(tone.surface(cx))
        .text_color(tone.ink(cx))
        .child(label.into())
}

#[derive(Clone, Copy)]
pub(super) enum Emphasis {
    Primary,
    Secondary,
    Quiet,
    Destructive,
}

pub(super) fn button(
    id: impl Into<ElementId>,
    label: impl Into<SharedString>,
    emphasis: Emphasis,
    cx: &App,
) -> Button {
    let base = ButtonCustomVariant::new(cx);
    let variant = match emphasis {
        Emphasis::Primary => base
            .color(rgb(0x5c46cc).into())
            .foreground(white())
            .hover(rgb(0x4d39b5).into())
            .active(rgb(0x422f9f).into()),
        Emphasis::Secondary => base
            .color(paper(cx))
            .foreground(ink(cx))
            .border(line(cx))
            .hover(subtle_surface(cx))
            .active(Tone::Neutral.surface(cx)),
        Emphasis::Quiet => base
            .foreground(secondary(cx))
            .hover(Tone::Neutral.surface(cx))
            .active(line(cx)),
        Emphasis::Destructive => base
            .foreground(Tone::Negative.ink(cx))
            .hover(Tone::Negative.surface(cx))
            .active(line(cx)),
    };
    Button::new(id).custom(variant).label(label)
}

pub(super) fn reveal() -> Animation {
    Animation::new(Duration::from_millis(140)).with_easing(ease_out_quint())
}
