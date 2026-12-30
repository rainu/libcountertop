package settingtest

import (
	"fmt"
	"reflect"
	"testing"
)

// Detached fails for every saved list, map or pointer that clone leaves shared with its original.
func Detached[T any](t *testing.T, clone func(T) T) {
	t.Helper()
	var v T
	fill(reflect.ValueOf(&v).Elem())
	c := clone(v)
	name := reflect.TypeFor[T]().Name()
	for _, path := range sharing(name, reflect.ValueOf(v), reflect.ValueOf(c)) {
		t.Errorf("%s is shared with its clone", path)
	}
	if !reflect.DeepEqual(v, c) {
		t.Errorf("a clone of %s differs from its original", name)
	}
}

func fill(v reflect.Value) {
	switch v.Kind() {
	case reflect.Struct:
		for f, field := range v.Fields() {
			if field.CanSet() && f.Tag.Get("json") != "-" {
				fill(field)
			}
		}
	case reflect.Array:
		for i := range v.Len() {
			fill(v.Index(i))
		}
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		fill(v.Index(0))
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		fill(v.Elem())
	case reflect.Map:
		key, elem := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
		fill(key)
		fill(elem)
		v.Set(reflect.MakeMap(v.Type()))
		v.SetMapIndex(key, elem)
	}
}

func sharing(path string, a, b reflect.Value) []string {
	var out []string
	switch a.Kind() {
	case reflect.Struct:
		for f, v := range a.Fields() {
			out = append(out, sharing(path+"."+f.Name, v, b.FieldByIndex(f.Index))...)
		}
	case reflect.Array:
		for i := range a.Len() {
			out = append(out, sharing(fmt.Sprintf("%s[%d]", path, i), a.Index(i), b.Index(i))...)
		}
	case reflect.Slice, reflect.Pointer, reflect.Map:
		if a.IsNil() || b.IsNil() {
			return nil
		}
		if a.Pointer() == b.Pointer() {
			return []string{path}
		}
		switch a.Kind() {
		case reflect.Slice:
			return sharing(path+"[0]", a.Index(0), b.Index(0))
		case reflect.Pointer:
			return sharing(path, a.Elem(), b.Elem())
		}
		for _, key := range a.MapKeys() {
			out = append(out, sharing(path+"[]", a.MapIndex(key), b.MapIndex(key))...)
		}
	}
	return out
}
