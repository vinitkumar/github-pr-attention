BINARY := pr-attention
CMD := ./cmd/pr-attention
LOCAL_BIN ?= $(HOME)/.local/bin

.PHONY: build test

build:
	@mkdir -p "$(LOCAL_BIN)"
	go build -o "$(LOCAL_BIN)/$(BINARY)" "$(CMD)"
	@echo "Installed $(BINARY) to $(LOCAL_BIN)/$(BINARY)"

test:
	go test ./...

DESKTOP := desktop
APP := $(DESKTOP)/target/PR Attention.app/Contents
PROFILE ?= release
# Prefer full Xcode for Metal even when xcode-select points at CommandLineTools.
XCODE := $(or $(DEVELOPER_DIR),$(firstword $(wildcard /Applications/Xcode.app/Contents/Developer)),$(shell xcode-select -p))

.PHONY: desktop
desktop:
	DEVELOPER_DIR="$(XCODE)" cargo build --locked --manifest-path $(DESKTOP)/Cargo.toml --profile $(PROFILE) $(if $(FEATURES),--features $(FEATURES))
	@mkdir -p "$(APP)/MacOS" "$(APP)/Resources"
	cp "$(DESKTOP)/target/$(if $(filter dev,$(PROFILE)),debug,$(PROFILE))/pr-attention-desktop" "$(APP)/MacOS/"
	cp "$(DESKTOP)/Info.plist" "$(APP)/"
	cp "$(DESKTOP)/AppIcon.icns" "$(APP)/Resources/"
	codesign --force --sign - "$(APP:/Contents=)"
