XRAY_CORE_DIR := .tmp/xray-core

default: xray-core
	PATH="$(PATH):$(HOME)/go/bin" go install golang.org/x/mobile/cmd/gomobile@latest
	PATH="$(PATH):$(HOME)/go/bin" gomobile init
	PATH="$(PATH):$(HOME)/go/bin" CGO_LDFLAGS="-Wl,-z,max-page-size=16384" gomobile bind -v -androidapi 21 -trimpath -ldflags='-s -w -buildid= -checklinkname=0' ./

# The xray-core version that go.mod requires, with the patches in patches/xray-core.
# go.mod replaces xray-core with this directory.
xray-core:
	@set -e ;\
	VERSION=$$(awk '$$1 == "github.com/xtls/xray-core" && $$2 ~ /^v/ { print $$2 }' go.mod) ;\
	test -n "$$VERSION" ;\
	SOURCE=$$(cd "$$(mktemp -d)" && go mod download -json "github.com/xtls/xray-core@$$VERSION" | awk -F '"' '$$2 == "Dir" { print $$4 }') ;\
	test -d "$$SOURCE" ;\
	rm -rf $(XRAY_CORE_DIR) ;\
	mkdir -p .tmp ;\
	cp -R "$$SOURCE" $(XRAY_CORE_DIR) ;\
	chmod -R u+w $(XRAY_CORE_DIR) ;\
	for PATCH in patches/xray-core/*.patch; do \
		patch -d $(XRAY_CORE_DIR) -p1 --forward --batch --quiet < "$$PATCH" ;\
	done ;\
	echo "Patched xray-core $$VERSION in $(XRAY_CORE_DIR)"

clean:
	@rm -rf *.aar *.jar .tmp

.PHONY: clean xray-core
