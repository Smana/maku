module github.com/Smana/maku/providers/reference

go 1.27.5

require (
	github.com/Smana/maku v0.0.0
	sigs.k8s.io/yaml v1.6.0
)

require go.yaml.in/yaml/v2 v2.4.5 // indirect

replace github.com/Smana/maku => ../..
