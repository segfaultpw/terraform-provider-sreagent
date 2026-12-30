package specs

import (
	"strings"

	"github.com/segfaultpw/terraform-provider-sreagent/internal/engine"
)

const adoptNote = " As a resource it adopts the settings the organization has: an attribute left out is left as it is, and destroying the resource leaves them in place."

// repositoryList is a set of repositories as owner/name. The platform matches a name in any
// case and answers its own spelling, sorted.
func repositoryList(name, desc string) engine.Attr {
	return engine.Attr{Name: name, Kind: engine.StringList, Unordered: true, Normalize: engine.Lower, Description: desc}
}

// SecurityFixSettings is data.sreagent_security_fix_settings and sreagent_security_fix_settings.
var SecurityFixSettings = func() engine.Spec {
	off := repositoryList("repositories_off", "The repositories (owner/name) no fix pull request is opened in, as the whole set; [] allows them all again.")
	off.RemovedWarning = "Removing %s from repositories_off lets fix pull requests open in it again."
	sp := readSingleton("security_fix_settings",
		"Whether SRE Agent opens security fix pull requests and cards by itself, and the repositories it stays out of; both switches are on until somebody changes them."+adoptNote+" Needs the infrastructure suite.",
		"v0.582.0 or later", infrastructureRefusal,
		engine.Attr{Name: "pull_requests", Kind: engine.Bool, Description: "Whether fix pull requests open by themselves."},
		engine.Attr{Name: "cards", Kind: engine.Bool, Description: "Whether fix cards are filed."},
		off,
		ro("repositories_stopped", engine.StringList, "The repositories stopped after closed pull requests."),
		ro("defaults", engine.Bool, "True while nobody has changed the switches."),
	)
	sp.Lifecycle = true
	sp.PlanFeature = infrastructureSuite
	sp.PlanAdoption = true
	sp.DestroyNote = "Fix pull requests and cards keep the current settings."
	sp.ReadDescription = "Whether SRE Agent opens security fix pull requests and cards by itself, and the repositories switched off or stopped." + dataSourceNote("security_fix_settings")
	return sp
}()

// readingListsDisjoint is the platform's refusal of a repository switched both ways.
func readingListsDisjoint(c engine.Config) []engine.Issue {
	on, op := c.Strings("repositories_on")
	off, fp := c.Strings("repositories_off")
	if op != engine.Present || fp != engine.Present {
		return nil
	}
	named := map[string]bool{}
	for _, r := range on {
		named[strings.ToLower(r)] = true
	}
	for _, r := range off {
		if named[strings.ToLower(r)] {
			return []engine.Issue{{Attr: "repositories_off", Summary: "A repository cannot be switched both on and off",
				Detail: r + " is in repositories_on and repositories_off. Keep it in one of them."}}
		}
	}
	return nil
}

// DependencySettings is data.sreagent_dependency_settings and sreagent_dependency_settings.
var DependencySettings = func() engine.Spec {
	sp := readSingleton("dependency_settings",
		"Which repositories are read for vulnerable dependencies, and whether GitHub's own security alerts are read."+adoptNote+" Available on every plan.",
		"v0.576.0 or later", "",
		engine.Attr{Name: "reading", Kind: engine.String, OneOf: []string{"all", "selected", "off"}, Description: "all (the default), selected (only the repositories included in code improvement) or off."},
		repositoryList("repositories_on", "The repositories (owner/name) switched on on their own, as the whole set, at most 500."),
		repositoryList("repositories_off", "The repositories (owner/name) switched off on their own, as the whole set, at most 500."),
		engine.Attr{Name: "github_alerts", Kind: engine.Bool, ChangeWarning: "Switching github_alerts off closes what only GitHub reported.", Description: "Whether GitHub's Dependabot, secret scanning and code scanning alerts are read."},
		ro("defaults", engine.Bool, "True while nobody has changed anything."),
		ro("updated_at", engine.String, "When the settings last changed, or null."),
	)
	sp.Lifecycle = true
	sp.PlanAdoption = true
	sp.DestroyNote = "Repositories keep being read as the current settings say."
	sp.Checks = []func(engine.Config) []engine.Issue{readingListsDisjoint}
	sp.ReadDescription = "Which repositories are read for vulnerable dependencies, and whether GitHub's own security alerts are read." + dataSourceNote("dependency_settings")
	return sp
}()
