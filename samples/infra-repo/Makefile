# The checks and helpers of an infra repo: the private repo that says what each
# host runs. mcsctl runs `make check` before each commit it makes here.

.PHONY: check hooks roll-secret

# check looks at what is staged, so run `git add` first. It needs Docker's
# compose command and python3. To let a change of the Minecraft version through
# without a hold before it, run it, or git commit, with ALLOW_VERSION_CHANGE=1.
check:
	@python3 tools/check.py

# hooks makes git run the check before every commit in this clone.
hooks:
	git config core.hooksPath hooks

# roll-secret gives one secret of a host a new random value:
#   make roll-secret HOST=server NAME=RCON_PASSWORD
roll-secret:
	@test -n "$(HOST)" && test -n "$(NAME)" || { echo "usage: make roll-secret HOST=<host> NAME=<name>" >&2; exit 2; }
	@sops decrypt --extract '["$(NAME)"]' "$(HOST)/secrets.env" >/dev/null
	@openssl rand -hex 32 | awk '{printf "\"%s\"", $$0}' | sops set --value-stdin "$(HOST)/secrets.env" '["$(NAME)"]'
	@echo "$(NAME) has a new value"
