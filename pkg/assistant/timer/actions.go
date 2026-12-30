package timer

import esphome "github.com/ygelfand/go-esphome-device"

func (t *Timers) Actions() []*esphome.Action {
	return []*esphome.Action{
		{
			Name:        "timer_stop",
			Description: "Stop the timer that is ringing.",
			Run:         func(esphome.Call) (any, error) { t.Stop(); return nil, nil },
		},
	}
}
