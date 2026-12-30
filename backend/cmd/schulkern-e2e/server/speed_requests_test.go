//go:build e2e

package server

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"uuid"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	"github.com/helios57/schulkern/backend/internal/core/authz"
	"github.com/helios57/schulkern/backend/internal/core/session"
	commonv1 "github.com/helios57/schulkern/backend/internal/gen/schulkern/common/v1"
	"github.com/helios57/schulkern/backend/internal/testfx"
)

// The requests of BenchmarkSchool: every RPC there is, with the IDs the school of the measurement has for each field.

// speedWorld is the server of the measurement; ids are the known IDs by the name of the field.
type speedWorld struct {
	*harness
	ids map[string][]string
}

// notMeasured are the RPCs the measurement leaves out, with the reason.
var notMeasured = map[string]string{
	"/schulkern.account.v1.AccountService/EndAllSessions": "it signs her out",
	"/schulkern.events.v1.EventService/Subscribe":         "the live stream never ends",
}

// requests are the requests of a method that the measurement sends: every known ID of each field in turn, in every view the caller has.
func (w *speedWorld) requests(input protoreflect.MessageType, roles authz.Role) (out []proto.Message, unknown []string) {
	type choice struct {
		set func(protoreflect.Message)
		id  bool
	}
	base := input.New()
	var variants []choice
	fields := input.Descriptor().Fields()
	for i := range fields.Len() {
		fd := fields.Get(i)
		name := string(fd.Name())
		if o := fd.ContainingOneof(); o != nil && !o.IsSynthetic() {
			continue
		}
		put := func(v protoreflect.Value) func(protoreflect.Message) {
			return func(m protoreflect.Message) {
				if fd.IsList() {
					m.Mutable(fd).List().Append(v)
				} else {
					m.Set(fd, v)
				}
			}
		}
		switch fd.Kind() {
		case protoreflect.StringKind:
			ids, known := w.ids[name]
			isID := name == "id" || name == "ids" || strings.HasSuffix(name, "_id") || strings.HasSuffix(name, "_ids")
			switch {
			case name == "idempotency_key":
			case isID && !known:
				unknown = append(unknown, name)
			case isID:
				for n, id := range ids {
					set := put(protoreflect.ValueOfString(id))
					if n == 0 {
						set(base)
					} else {
						clearAnd := func(m protoreflect.Message) { m.Clear(fd); set(m) }
						variants = append(variants, choice{clearAnd, true})
					}
				}
			case name == "locale":
				put(protoreflect.ValueOfString("de-CH"))(base)
			case name == "query" || name == "name":
				variants = append(variants, choice{put(protoreflect.ValueOfString("Zmark")), false})
			}
		case protoreflect.EnumKind:
			if name == "view" {
				for _, view := range session.Roles(roles) {
					variants = append(variants, choice{put(protoreflect.ValueOfEnum(view.Number())), false})
				}
				continue
			}
			values := fd.Enum().Values()
			for n := 1; n < values.Len(); n++ {
				v := protoreflect.ValueOfEnum(values.Get(n).Number())
				if n == 1 && !fd.HasPresence() {
					put(v)(base)
				} else {
					variants = append(variants, choice{func(m protoreflect.Message) { m.Clear(fd); put(v)(m) }, false})
				}
			}
		case protoreflect.MessageKind:
			if fd.Message().FullName() == "schulkern.common.v1.LocalDate" && !fd.IsList() {
				day := (&commonv1.LocalDate{Year: 2026, Month: 11, Day: 16}).ProtoReflect()
				variants = append(variants, choice{put(protoreflect.ValueOfMessage(day)), false})
			}
		case protoreflect.Int32Kind:
			if name == "weekday" {
				variants = append(variants, choice{put(protoreflect.ValueOfInt32(1)), false})
			}
		}
	}
	add := func(m protoreflect.Message) {
		if fd := fields.ByName("idempotency_key"); fd != nil {
			m.Set(fd, protoreflect.ValueOfString(uuid.New().String()))
		}
		out = append(out, m.Interface())
	}
	add(proto.Clone(base.Interface()).ProtoReflect())
	for _, v := range variants {
		m := proto.Clone(base.Interface()).ProtoReflect()
		v.set(m)
		add(m)
	}
	if len(variants) > 1 { // all at once: a day with its weekday, a name with its kind
		m := proto.Clone(base.Interface()).ProtoReflect()
		for _, v := range variants {
			if !v.id {
				v.set(m)
			}
		}
		add(m)
	}
	return out, unknown
}

// ask calls an RPC and returns what it answers with, one message or the messages of a stream.
func ask(who *testfx.RPC, name string, req proto.Message, output protoreflect.MessageType) (code int, msg string, answers []proto.Message) {
	stream := who.Open(name, req)
	for {
		m := output.New().Interface()
		r, ok := who.Recv(stream, m)
		if !ok {
			return r.Code, r.Message, answers
		}
		answers = append(answers, m)
	}
}

// shortRequest names the fields a request sets, without the keys.
func shortRequest(m proto.Message) string {
	var out []string
	m.ProtoReflect().Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		if fd.Name() != "idempotency_key" {
			out = append(out, string(fd.Name()))
		}
		return true
	})
	return strings.Join(out, ", ")
}

type speedMethod struct {
	input, output protoreflect.MessageType
}

// speedMethods are all RPCs of the installation.
func speedMethods(t testing.TB) map[string]speedMethod {
	t.Helper()
	out := map[string]speedMethod{}
	var rpcs []protoreflect.MethodDescriptor
	protoregistry.GlobalFiles.RangeFiles(func(f protoreflect.FileDescriptor) bool {
		if strings.HasPrefix(string(f.Package()), "schulkern.") {
			for i := range f.Services().Len() {
				for j := range f.Services().Get(i).Methods().Len() {
					rpcs = append(rpcs, f.Services().Get(i).Methods().Get(j))
				}
			}
		}
		return true
	})
	if len(rpcs) < 300 {
		t.Fatalf("only %d RPCs", len(rpcs))
	}
	for _, rpc := range rpcs {
		name := fmt.Sprintf("/%s/%s", rpc.Parent().FullName(), rpc.Name())
		in, err := protoregistry.GlobalTypes.FindMessageByName(rpc.Input().FullName())
		if err != nil {
			t.Fatal(err)
		}
		res, err := protoregistry.GlobalTypes.FindMessageByName(rpc.Output().FullName())
		if err != nil {
			t.Fatal(err)
		}
		out[name] = speedMethod{in, res}
	}
	return out
}

// readsOnly tells whether an RPC only reads, or writes a file of what it reads.
func readsOnly(fullMethod string) bool {
	method := fullMethod[strings.LastIndex(fullMethod, "/")+1:]
	return authz.ReadOnlyRPC(fullMethod) || slices.Contains([]string{"ReadChildList", "PrintChildList", "OpenConfirmations"}, method) ||
		slices.ContainsFunc([]string{"Get", "List", "Export"}, func(word string) bool { return strings.HasPrefix(method, word) })
}
