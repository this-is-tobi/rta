package codec

import (
	"context"
	"errors"

	"github.com/this-is-tobi/rta/internal/datapath"
	"github.com/this-is-tobi/rta/pkg/view"
)

// partOf is what a path names in a value that was read.
func partOf(ctx context.Context, path datapath.Path, v any, looked *lookups) (any, error) {
	part, err := path.Find(looking{ctx: ctx, looked: looked}, v)
	var missing *datapath.Missing
	if errors.As(err, &missing) {
		return nil, view.Errorf("codec.data.nopath", "%s", missing.Says).WithHint(missing.Hint).WithInput("pick")
	}
	return part, err
}

// readPath reads the input that says which part is wanted.
func readPath(text string) (datapath.Path, *view.Error) {
	path, err := datapath.Parse(text)
	if err == nil {
		return path, nil
	}
	verr := view.Errorf("codec.data.pick", "not a path: %v", err).WithInput("pick")
	var wrong *datapath.Error
	if errors.As(err, &wrong) {
		verr = verr.WithHint(wrong.Hint)
	}
	return path, verr
}

// looking is how a path looks into what the readers make of a text. A mapping is
// asked for one key, and not written out with what it merges (sink.entries): a
// list of a thousand entries that merge one long base would be written out a
// thousand times, for a value of each.
type looking struct {
	ctx    context.Context
	looked *lookups
}

func (l looking) Kind(v any) string { return kindOf(v) }

func (l looking) Items(v any) []any {
	items, _ := v.([]any)
	return items
}

func (l looking) Get(v any, key string) (any, bool, error) {
	o, ok := v.(*ordered)
	if !ok {
		return nil, false, nil
	}
	return l.get(o, key)
}

// get goes by the rule that entries writes by: a mapping's own key wins over one
// it was given, and of two it was given the first does.
func (l looking) get(o *ordered, key string) (any, bool, error) {
	if err := stopped(l.ctx); err != nil {
		return nil, false, err
	}
	if err := l.looked.spend(key); err != nil {
		return nil, false, err
	}
	if i := o.find(key); i >= 0 {
		return o.vals[i], true, nil
	}
	for _, m := range o.merges {
		if v, has, err := l.get(m.from, key); has || err != nil {
			return v, has, err
		}
	}
	return nil, false, nil
}

// Keys is asked for one mapping, by a refusal, so it writes that one out.
func (l looking) Keys(v any) []string {
	o, ok := v.(*ordered)
	if !ok {
		return nil
	}
	keys, _, _ := (&sink{ctx: l.ctx, looked: l.looked}).entries(o)
	return keys
}
