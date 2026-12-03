package provider

import "fmt"

// Service 是 CLI 唯一依赖的 provider 业务契约。
type Service interface {
	TaskProvider
	IterationProvider
	ProjectProvider
}
type service struct {
	TaskProvider
	IterationProvider
	ProjectProvider
}

var factories = map[string]func(string) Service{
	"file": func(root string) Service {
		return service{TaskProvider: fileTasks{root}, IterationProvider: fileIterations{root}, ProjectProvider: fileProjects{root}}
	},
	"ones.cn": func(root string) Service {
		return service{TaskProvider: onesTasks{root}, IterationProvider: onesIterations{root}, ProjectProvider: onesProjects{root}}
	},
}

// Open 按最近一次连接结果创建 provider 实例。
func Open(root string) (Service, error) {
	name, err := Selected(root)
	if err != nil {
		return nil, err
	}
	factory, ok := factories[name]
	if !ok {
		return nil, fmt.Errorf("provider is not registered")
	}
	return factory(root), nil
}
