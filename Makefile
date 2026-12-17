# Local Compose stack.
#
#   make up           Start (build + up)
#   make down         Stop; keep volumes
#   make down WIPE=1  Stop; delete Compose volumes
#   make down-wipe    Same as WIPE=1
#   make db-clear          Delete the SQLite catalog; restart API
#   make install-requirements  Host Node, Go, and corepack pnpm
#   make e2e-wipe          Stop the e2e stack and delete its state
#
# WIPE does not delete bind-mounted ./data/photos (or ./data/cache).
# db-clear deletes only the catalog file, never photos or thumbs.

COMPOSE ?= docker compose
REQUIRE_ENV := test -f memries.yaml || { echo "Missing memries.yaml (copy memries.example.yaml; see README quick start)" >&2; exit 1; }

.PHONY: help up down down-wipe db-clear build build-pi build-deb build-desktop build-apk e2e e2e-down e2e-wipe install-requirements

help:
	$(info make up              Start the stack (docker compose up -d --build))
	$(info make down            Stop containers; keep volumes)
	$(info make down WIPE=1     Stop, wipe Compose volumes)
	$(info make down-wipe       Alias for make down WIPE=1)
	$(info make db-clear        Delete the SQLite catalog; restart the API)
	$(info make build           turbo run build (host Node/Go/pnpm required))
	$(info make build-pi        server + indexer for the box into dist/pi (needs Docker))
	$(info make build-deb       the installable .deb into dist/deb (builds the frontend + binaries first; VERSION=x.y.z to bump))
	$(info make build-desktop   the macOS or Windows archive for this machine into dist/desktop (needs libvips))
	$(info make build-apk       the Android sync app into dist/apk (needs Docker; KEYSTORE=dir to sign))
	$(info make install-requirements  Host Node 22, Go 1.26, corepack pnpm)
	$(info make e2e             Playwright BDD against the isolated memries-e2e stack)
	$(info make e2e-down        Stop the isolated e2e stack; keep its state)
	$(info make e2e-wipe        Stop it and delete its state)
	$(info                      Bind-mounted ./data/photos is not removed.)
	@exit 0

up:
	$(REQUIRE_ENV)
	$(COMPOSE) up -d --build

down:
ifeq ($(WIPE),1)
	$(COMPOSE) down -v --remove-orphans
else
	$(COMPOSE) down --remove-orphans
endif

down-wipe:
	$(MAKE) down WIPE=1

db-clear:
	$(REQUIRE_ENV)
	$(COMPOSE) stop backend
	./apps/scripts/db-clear/db-clear.sh
	$(COMPOSE) start backend

build-pi:
	./apps/scripts/build-pi/build-pi.sh

# The frontend first: the package carries the built interface, and a stale
# dist/ ships an old UI beside a new server with nothing to say so.
#
# VERSION=0.1.1 bumps the package version. apt refuses a version it already
# has, so rebuilding the same one means `apt install --reinstall`; bumping is
# the tidier half of that choice.
build-deb:
	pnpm --filter @memries/frontend build
	$(MAKE) build-pi
	./apps/scripts/build-deb/build-deb.sh $(if $(VERSION),--version $(VERSION))

# The archive for the machine this runs on: macOS, or Windows from an MSYS2
# UCRT64 shell (ADR 0037).
build-desktop:
	pnpm --filter @memries/frontend build
	./apps/scripts/build-desktop/build-desktop.sh $(if $(VERSION),--version $(VERSION))

# The Android sync app (ADR 0034), unit tests included. KEYSTORE is a folder
# outside the repository holding keystore.properties and the key.
build-apk:
	./apps/scripts/build-apk/build-apk.sh $(if $(KEYSTORE),--keystore $(KEYSTORE))

install-requirements:
	./apps/scripts/install-requirements/install-requirements.sh

build:
	pnpm exec turbo run build

e2e:
	$(REQUIRE_ENV)
	pnpm --filter @memries/e2e test

e2e-headed:
	$(REQUIRE_ENV)
	pnpm --filter @memries/e2e test:headed

e2e-down:
	$(REQUIRE_ENV)
	pnpm --filter @memries/e2e run stack:down

# A clean slate. Not needed for schema changes: those are migrations and the
# catalog upgrades on the next stack up (ADR 0014).
e2e-wipe:
	$(REQUIRE_ENV)
	pnpm --filter @memries/e2e run stack:wipe
