package toolchain

var (
	Baseline = []Requirement{{Tool: "git"}}
	Defaults = []Requirement{{Tool: "go", MinVersion: "1.27"}, {Tool: "node", MinVersion: "22.13"}, {Tool: "corepack"}}
)

func Merge(lists ...[]Requirement) []Requirement {
	var merged []Requirement
	index := map[string]int{}
	for _, list := range lists {
		for _, requirement := range list {
			at, seen := index[requirement.Tool]
			if !seen {
				index[requirement.Tool] = len(merged)
				merged = append(merged, requirement)
				continue
			}
			merged[at].MinVersion = higherMinimum(merged[at].MinVersion, requirement.MinVersion)
		}
	}
	return merged
}

func ForTasks(declared [][]Requirement) []Requirement {
	for _, list := range declared {
		if len(list) > 0 {
			return Merge(append([][]Requirement{Baseline}, declared...)...)
		}
	}
	return Merge(Baseline, Defaults)
}

func NotJoined() []Requirement { return Merge(Baseline, Defaults) }
