package ci

import (
	"github.com/pyrlyn/ci/pipeline"
	shared "github.com/pyrlyn/ci/steps"
)

// Order: go vet, then the tests and the build, then SonarQube Cloud. A failed job stops the rest.
// A pull request starts CI once, when it is opened or marked ready for review; drafts and later
// pushes start nothing. Comment `/ci` or `run ci` on the pull request to run it for the last commit
// (ci-command.yml). GitHub does not count such a run on the pull request, so `manual-result` copies
// its result to the commit.
workflows: ci: {
	name: "CI"
	on: {
		push: branches:      ["main"]
		pull_request: types: pipeline.#PullRequestTypes
		workflow_dispatch: null
	}
	permissions: contents: "read"

	// A pull request and the manual runs on its branch share a group, so a new run replaces the old one.
	concurrency: pipeline.#Concurrency & {#push: "ref", "cancel-in-progress": "${{ github.event_name != 'push' }}"}
	jobs: {
		workflows: pipeline.#Generated
		vet: {
			if:                pipeline.#NotDraft
			"runs-on":         "ubuntu-latest"
			"timeout-minutes": 10
			steps: [{
				uses: shared.#Actions.checkout.ref
				with: "persist-credentials": false
			}, {
				uses: shared.#Actions.setupGo.ref
				with: {
					"go-version-file": "cli/go.mod"
					cache:             false
				}
			}, {
				name:                "Vet"
				"working-directory": "cli"
				run:                 "go vet ./..."
			}]
		}
		go: {
			needs:             ["workflows", "vet"]
			"runs-on":         "ubuntu-latest"
			"timeout-minutes": 10
			steps: [{
				uses: shared.#Actions.checkout.ref
				with: {
					"fetch-depth":         0
					"persist-credentials": false
				}
			}, {
				uses: shared.#Actions.setupGo.ref
				with: {
					"go-version-file": "cli/go.mod"
					cache:             false
				}
			}, {
				name:                "Test and build"
				"working-directory": "cli"
				run: """
					go test ./...
					go build ./...

					"""
			}]
		}
		sonar: {
			if:                "${{ github.event_name != 'pull_request' || (!github.event.pull_request.draft && github.event.pull_request.head.repo.full_name == github.repository && github.actor != 'dependabot[bot]' && github.event.pull_request.user.login != 'dependabot[bot]') }}"
			needs:             "go"
			"runs-on":         "ubuntu-latest"
			"timeout-minutes": 10
			steps: [{
				uses: shared.#Actions.checkout.ref
				with: {
					"fetch-depth":         0
					"persist-credentials": false
				}
			}, {
				uses: shared.#Actions.setupGo.ref
				with: {
					"go-version-file": "cli/go.mod"
					cache:             false
				}
			}, {
				// sonar-project.properties reads the profile.
				name:                "Test coverage"
				"working-directory": "cli"
				run:                 "go test -coverprofile=coverage.out ./..."
			}, {
				name: "SonarQube Cloud scan"
				uses: shared.#Actions.sonar.ref
				env: SONAR_TOKEN: "${{ secrets.SONAR_TOKEN }}"
			}]
		}
		"manual-result": pipeline.#ManualResult & {needs: ["workflows", "vet", "go", "sonar"]}
	}
}
