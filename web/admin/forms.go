package admin

import (
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-playground/validator/v10"

	"quickwasters-cms/web/admin/views"
)

// Admin forms are decoded into the same DTO structs the JSON API binds, using
// their json tag names as form field names, and validated with the same
// `binding` tags. That keeps one rule set for both admins.
//
// Field naming:
//   - scalars:            name, location_id
//   - slices of structs:  terminals[0][name], terminals[0][operating_hours][1][day_id]
//   - slices of scalars:  destination_type_ids  (repeated)
//   - checkboxes:         a hidden "false" input precedes the checkbox; the last
//     value wins, so unchecked boxes decode as false (views.CheckField renders both).
//   - optional lists:     a pointer-to-slice is set when any of its rows is present
//     or when an empty marker input with the bare name is present (so "no rows"
//     can be saved).

var timeType = reflect.TypeOf(time.Time{})

// decodeForm fills dst (a pointer to a struct) from form values. Values that
// cannot be parsed are reported in the returned FieldErrors.
func decodeForm(values url.Values, dst any) views.FieldErrors {
	errs := views.FieldErrors{}
	decodeStruct(values, "", reflect.ValueOf(dst).Elem(), errs)
	return errs
}

func fieldName(field reflect.StructField) string {
	name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
	if name == "-" {
		return ""
	}
	if name == "" {
		return field.Name
	}
	return name
}

func joinKey(prefix, name string) string {
	if prefix == "" {
		return name
	}
	return prefix + "[" + name + "]"
}

func decodeStruct(values url.Values, prefix string, v reflect.Value, errs views.FieldErrors) {
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		if !field.IsExported() {
			continue
		}
		name := fieldName(field)
		if name == "" {
			continue
		}
		decodeValue(values, joinKey(prefix, name), v.Field(i), errs)
	}
}

func decodeValue(values url.Values, key string, v reflect.Value, errs views.FieldErrors) {
	switch {
	case v.Kind() == reflect.Pointer:
		elem := v.Type().Elem()
		if elem.Kind() == reflect.Slice {
			if !present(values, key) && len(views.RowIndexes(values, key)) == 0 {
				return
			}
		} else if raw, ok := last(values, key); !ok || (raw == "" && elem.Kind() != reflect.String) {
			return
		}
		target := reflect.New(elem)
		decodeValue(values, key, target.Elem(), errs)
		v.Set(target)
	case v.Type() == timeType:
		raw, _ := last(values, key)
		if raw == "" {
			return
		}
		parsed, err := parseFormTime(raw)
		if err != nil {
			errs[key] = "Enter a valid date and time"
			return
		}
		v.Set(reflect.ValueOf(parsed))
	case v.Kind() == reflect.Struct:
		decodeStruct(values, key, v, errs)
	case v.Kind() == reflect.Slice:
		decodeSlice(values, key, v, errs)
	default:
		raw, _ := last(values, key)
		if problem := setScalar(v, raw); problem != "" {
			errs[key] = problem
		}
	}
}

func decodeSlice(values url.Values, key string, v reflect.Value, errs views.FieldErrors) {
	elem := v.Type().Elem()
	if elem.Kind() == reflect.Struct && elem != timeType {
		indexes := views.RowIndexes(values, key)
		slice := reflect.MakeSlice(v.Type(), len(indexes), len(indexes))
		for i, index := range indexes {
			decodeStruct(values, fmt.Sprintf("%s[%d]", key, index), slice.Index(i), errs)
		}
		v.Set(slice)
		return
	}
	raws := append(append([]string{}, values[key]...), values[key+"[]"]...)
	slice := reflect.MakeSlice(v.Type(), 0, len(raws))
	for _, raw := range raws {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		item := reflect.New(elem).Elem()
		if problem := setScalar(item, raw); problem != "" {
			errs[key] = problem
			continue
		}
		slice = reflect.Append(slice, item)
	}
	v.Set(slice)
}

// setScalar sets v from a form value. A value it can't read gives the message
// shown under the field; "" means it was set.
func setScalar(v reflect.Value, raw string) (problem string) {
	raw = strings.TrimSpace(raw)
	switch v.Kind() {
	case reflect.String:
		v.SetString(raw)
	case reflect.Bool:
		v.SetBool(raw == "true" || raw == "on" || raw == "1")
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if raw == "" {
			v.SetInt(0)
			return ""
		}
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return "Enter a whole number"
		}
		v.SetInt(n)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if raw == "" {
			v.SetUint(0)
			return ""
		}
		n, err := strconv.ParseUint(raw, 10, 64)
		if err != nil {
			return "Enter a whole number of 0 or more"
		}
		v.SetUint(n)
	case reflect.Float32, reflect.Float64:
		if raw == "" {
			v.SetFloat(0)
			return ""
		}
		n, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return "Enter a number"
		}
		v.SetFloat(n)
	}
	return ""
}

// parseFormTime accepts datetime-local values (read as London time), bare times
// (stored on 1970-01-01 UTC, the operating-hours convention) and RFC 3339.
func parseFormTime(raw string) (time.Time, error) {
	if t, err := time.ParseInLocation("2006-01-02T15:04", raw, views.London); err == nil {
		return t, nil
	}
	if t, err := time.Parse("15:04", raw); err == nil {
		return time.Date(1970, 1, 1, t.Hour(), t.Minute(), 0, 0, time.UTC), nil
	}
	return time.Parse(time.RFC3339, raw)
}

func last(values url.Values, key string) (string, bool) {
	all, ok := values[key]
	if !ok || len(all) == 0 {
		return "", false
	}
	return all[len(all)-1], true
}

func present(values url.Values, key string) bool {
	_, ok := values[key]
	return ok
}

var (
	validateOnce sync.Once
	validate     *validator.Validate
)

// formValidator checks `binding` tags like gin does, but reports json field
// names so errors map back to form inputs.
func formValidator() *validator.Validate {
	validateOnce.Do(func() {
		validate = validator.New()
		validate.SetTagName("binding")
		validate.RegisterTagNameFunc(func(field reflect.StructField) string {
			return fieldName(field)
		})
	})
	return validate
}

// validateForm runs the DTO's binding rules and returns errors keyed by form field name.
func validateForm(dst any, errs views.FieldErrors) views.FieldErrors {
	if errs == nil {
		errs = views.FieldErrors{}
	}
	validateValue(reflect.ValueOf(dst), "", errs)
	return errs
}

// validateValue validates a struct and then each row of its struct slices.
// The DTOs have no `dive` tags, so rows are walked here; this makes the admin
// check nested rows without changing what the JSON API accepts.
func validateValue(v reflect.Value, prefix string, errs views.FieldErrors) {
	for v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return
	}
	var failures validator.ValidationErrors
	if errors.As(formValidator().Struct(v.Addr().Interface()), &failures) {
		for _, failure := range failures {
			key := formKey(failure.Namespace())
			if prefix != "" {
				key = nestKey(prefix, key)
			}
			if _, exists := errs[key]; !exists {
				errs[key] = validationMessage(failure)
			}
		}
	}
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		name := fieldName(t.Field(i))
		field := v.Field(i)
		if name == "" || !t.Field(i).IsExported() {
			continue
		}
		if field.Kind() == reflect.Pointer && !field.IsNil() {
			field = field.Elem()
		}
		if field.Kind() != reflect.Slice || field.Type().Elem().Kind() != reflect.Struct || field.Type().Elem() == timeType {
			continue
		}
		for row := 0; row < field.Len(); row++ {
			validateValue(field.Index(row).Addr(), fmt.Sprintf("%s[%d]", joinKey(prefix, name), row), errs)
		}
	}
}

// nestKey places a row-relative key ("min_days" or "tiers[0][x]") under prefix.
func nestKey(prefix, key string) string {
	name, rest, _ := strings.Cut(key, "[")
	if rest != "" {
		rest = "[" + rest
	}
	return prefix + "[" + name + "]" + rest
}

// formKey turns "Dto.location_services[0].pricing_tiers[1].min_days" into
// "location_services[0][pricing_tiers][1][min_days]".
func formKey(namespace string) string {
	parts := strings.Split(namespace, ".")[1:]
	var b strings.Builder
	for i, part := range parts {
		name, index, hasIndex := strings.Cut(part, "[")
		if i == 0 {
			b.WriteString(name)
		} else {
			b.WriteString("[" + name + "]")
		}
		if hasIndex {
			b.WriteString("[" + index)
		}
	}
	return b.String()
}

func validationMessage(failure validator.FieldError) string {
	switch failure.Tag() {
	case "required":
		if strings.HasSuffix(failure.Field(), "_id") {
			return "Choose an option"
		}
		return "This field is required"
	case "email":
		return "Enter a valid email address"
	case "gt":
		return "Must be greater than " + failure.Param()
	case "gte":
		return "Must be " + failure.Param() + " or more"
	case "lte":
		return "Must be at most " + failure.Param()
	case "lt":
		return "Must be less than " + failure.Param()
	case "min":
		if failure.Kind() == reflect.String {
			return "Must be at least " + failure.Param() + " characters"
		}
		return "Must be at least " + failure.Param()
	case "max":
		if failure.Kind() == reflect.String {
			return "Must be at most " + failure.Param() + " characters"
		}
		return "Must be at most " + failure.Param()
	case "oneof":
		return "Choose one of the options"
	}
	return "This value is not valid"
}
