APP_NAME := suture
VERSION  := 0.1.2
LDFLAGS  := -s -w -X github.com/okysu/suture/internal/version.Version=v$(VERSION)
DIST_DIR := dist
WIN_HOST := okysu@10.126.126.1

.PHONY: all test vet build-linux build-windows build-darwin-arm64 build-darwin-amd64 package clean deploy-win

all: test vet build-linux build-windows build-darwin-arm64 build-darwin-amd64

test:
	go test -v ./...

vet:
	go vet ./...

build-linux:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="$(LDFLAGS)" -o $(APP_NAME) .

build-windows:
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="$(LDFLAGS) -H=windowsgui" -o $(APP_NAME).exe .

build-darwin-arm64:
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags="$(LDFLAGS)" -o $(APP_NAME)-darwin-arm64 .

build-darwin-amd64:
	CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -trimpath -ldflags="$(LDFLAGS)" -o $(APP_NAME)-darwin-amd64 .

package: test vet build-linux build-windows build-darwin-arm64 build-darwin-amd64
	@rm -rf $(DIST_DIR)
	@mkdir -p $(DIST_DIR)/$(APP_NAME)-$(VERSION)-linux-amd64
	@cp $(APP_NAME) assets/icon.png LICENSE README.md README.zh-CN.md $(DIST_DIR)/$(APP_NAME)-$(VERSION)-linux-amd64/
	@printf '[Desktop Entry]\nType=Application\nName=Suture\nComment=Cross-OS KVM, Lazy Clipboard & SuperHub\nExec=suture\nIcon=suture\nCategories=Utility;Network;\nTerminal=false\n' > $(DIST_DIR)/$(APP_NAME)-$(VERSION)-linux-amd64/suture.desktop
	@tar -C $(DIST_DIR) -czf $(DIST_DIR)/$(APP_NAME)-$(VERSION)-linux-amd64.tar.gz $(APP_NAME)-$(VERSION)-linux-amd64
	@mkdir -p $(DIST_DIR)/$(APP_NAME)-$(VERSION)-windows-amd64
	@cp $(APP_NAME).exe assets/icon.png LICENSE README.md README.zh-CN.md $(DIST_DIR)/$(APP_NAME)-$(VERSION)-windows-amd64/
	@cd $(DIST_DIR) && zip -qr $(APP_NAME)-$(VERSION)-windows-amd64.zip $(APP_NAME)-$(VERSION)-windows-amd64
	@mkdir -p $(DIST_DIR)/$(APP_NAME)-$(VERSION)-darwin-arm64
	@cp $(APP_NAME)-darwin-arm64 $(DIST_DIR)/$(APP_NAME)-$(VERSION)-darwin-arm64/$(APP_NAME)
	@cp assets/icon.png LICENSE README.md README.zh-CN.md $(DIST_DIR)/$(APP_NAME)-$(VERSION)-darwin-arm64/
	@tar -C $(DIST_DIR) -czf $(DIST_DIR)/$(APP_NAME)-$(VERSION)-darwin-arm64.tar.gz $(APP_NAME)-$(VERSION)-darwin-arm64
	@mkdir -p $(DIST_DIR)/$(APP_NAME)-$(VERSION)-darwin-amd64
	@cp $(APP_NAME)-darwin-amd64 $(DIST_DIR)/$(APP_NAME)-$(VERSION)-darwin-amd64/$(APP_NAME)
	@cp assets/icon.png LICENSE README.md README.zh-CN.md $(DIST_DIR)/$(APP_NAME)-$(VERSION)-darwin-amd64/
	@tar -C $(DIST_DIR) -czf $(DIST_DIR)/$(APP_NAME)-$(VERSION)-darwin-amd64.tar.gz $(APP_NAME)-$(VERSION)-darwin-amd64
	@rm -f $(APP_NAME)-darwin-arm64 $(APP_NAME)-darwin-amd64
	@ls -lh $(DIST_DIR)/*.tar.gz $(DIST_DIR)/*.zip

deploy-win: build-windows
	ssh -o BatchMode=yes -o ConnectTimeout=5 $(WIN_HOST) "taskkill /IM $(APP_NAME).exe /F 2>nul || ver >nul"
	scp -o BatchMode=yes -o ConnectTimeout=10 $(APP_NAME).exe $(WIN_HOST):Downloads/$(APP_NAME).exe

clean:
	rm -rf $(DIST_DIR) $(APP_NAME) $(APP_NAME).exe $(APP_NAME)-darwin-arm64 $(APP_NAME)-darwin-amd64
