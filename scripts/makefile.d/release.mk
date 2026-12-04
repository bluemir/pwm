##@ Release
RELEASE_TARGETS = \
	linux/amd64 \
	linux/arm64 \
	darwin/amd64 \
	darwin/arm64

RELEASE_DIR = build/release/$(VERSION)
RELEASE_BINS = $(foreach target,$(RELEASE_TARGETS),$(RELEASE_DIR)/$(APP_NAME)-$(subst /,-,$(target)))
RELEASE_CHECKSUMS = $(RELEASE_DIR)/checksums.txt

.PHONY: release
release: fmt vet test $(RELEASE_CHECKSUMS) ## Build release binaries for all supported OS/arch targets
	@ls -lh $(RELEASE_DIR)

$(RELEASE_DIR)/$(APP_NAME)-%: $(GO_SOURCES) $(MAKEFILE_LIST) | runtime/tools/go
	@mkdir -p $(RELEASE_DIR)
	$(eval GOOS_VAL := $(word 1,$(subst -, ,$*)))
	$(eval GOARCH_VAL := $(word 2,$(subst -, ,$*)))
	CGO_ENABLED=0 GOOS=$(GOOS_VAL) GOARCH=$(GOARCH_VAL) go build \
		-tags prod \
		-trimpath \
		-ldflags "\
			-s -w \
			-X '$(IMPORT_PATH)/internal/buildinfo.BuildMode=prod' \
			-X '$(IMPORT_PATH)/internal/buildinfo.AppName=$(APP_NAME)' \
			-X '$(IMPORT_PATH)/internal/buildinfo.Version=$(VERSION)' \
			-X '$(IMPORT_PATH)/internal/buildinfo.BuildTime=$(shell go run scripts/tools/date/main.go)' \
		" \
		$(OPTIONAL_BUILD_ARGS) \
		-o $@ .

$(RELEASE_CHECKSUMS): $(RELEASE_BINS)
	cd $(RELEASE_DIR) && sha256sum $(notdir $(RELEASE_BINS)) > $(notdir $@)

.PHONY: release-upload
release-upload: release ## Upload release binaries as a draft GitHub Release (requires gh CLI and git tag)
	@command -v gh >/dev/null 2>&1 || { \
		echo "gh CLI is not installed. See https://cli.github.com/" >&2; \
		exit 1; \
	}
	@git describe --exact-match --tags HEAD >/dev/null 2>&1 || { \
		echo "HEAD is not tagged. Create a tag first (e.g. git tag v0.1.0 && git push --tags)." >&2; \
		exit 1; \
	}
	gh release create "$(VERSION)" \
		$(RELEASE_BINS) $(RELEASE_CHECKSUMS) \
		--draft \
		--title "$(VERSION)" \
		--generate-notes
