package ci

import "github.com/pyrlyn/ci/pipeline"

pipeline.#Project

// Actions that only this repository uses; the common ones are in github.com/pyrlyn/ci/steps.
pins: {
	setupGo: {repo: "actions/setup-go", sha: "4b73464bb391d4059bd26b0524d20df3927bd417", tag: "v6.3.0"}
}
