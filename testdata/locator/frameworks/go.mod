module example.com/hatchery

go 1.22

require (
	github.com/google/wire v0.0.0
	go.uber.org/dig v0.0.0
	go.uber.org/fx v0.0.0
)

replace go.uber.org/fx => ./third_party/fx

replace go.uber.org/dig => ./third_party/dig

replace github.com/google/wire => ./third_party/wire
