.PHONY: e2e e2e-check

e2e-check:
	cd .. && AGENTMARK_E2E_FIXTURES=$(CURDIR)/e2e/fixtures go test -count=1 -run TestEveryFixtureIsSealedGoldenAndImpersonal -v ./e2e

e2e:
	cd .. && AGENTMARK_TASKS_DIR=$(CURDIR) AGENTMARK_E2E_FIXTURES=$(CURDIR)/e2e/fixtures AGENTMARK_E2E=1 AGENTMARK_E2E_JUDGE=replay go test -count=1 -timeout 60m -run 'TestEveryFixtureIsSealedGoldenAndImpersonal|TestEndToEnd' -v ./e2e
