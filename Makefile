BINARY := debrid-sync

.PHONY: build test vet clean install install-skills

build:
	go build -trimpath -o $(BINARY) .

test:
	go test -v -race ./...

vet:
	go vet ./...

install:
	go install -trimpath .

install-skills:
	./install.sh --skills-only

clean:
	rm -f $(BINARY)
