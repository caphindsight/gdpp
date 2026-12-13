package syntax_0

import (
	"fmt"
	"slices"
	"strings"
)

// structModel is a checked struct: a C++ value type, which Godot sees as a Dictionary of its fields, and of Callables
// of its funcs, those without @static or @private. Godot sees its @static funcs without @private as the static methods
// of a class of its name, which has no objects. Its @factory adds a @static func to them, which makes a struct from its fields' values.
type structModel struct {
	name    string
	st      *Struct
	fields  []*varModel
	funcs   []*funcModel
	codes   []*Code // decl and impl blocks.
	globals []*Code // @global decl and impl blocks, outside the struct and namespace godot.
}

// fileStructs returns the structs that file declares: the file-level one first.
func fileStructs(file *File) []*Struct {
	if file.FileStruct != nil {
		return append([]*Struct{file.FileStruct}, file.InlineStructs...)
	}
	return file.InlineStructs
}

// exposed reports whether the Dictionary of the struct has a Callable of f.
func (f *funcModel) exposed() bool {
	return !f.static && !f.isPrivate
}

// statics returns the @static funcs of the struct that scripts call.
func (s *structModel) statics() []*funcModel {
	var funcs []*funcModel
	for _, f := range s.funcs {
		if f.static && !f.isPrivate {
			funcs = append(funcs, f)
		}
	}
	return funcs
}

// class returns the class of the struct's statics, as the documentation sees it.
func (s *structModel) class() *classModel {
	return &classModel{name: s.name, base: "Object", cls: &Class{Doc: s.st.Doc}, funcs: s.statics(), statics: true}
}

// buildStructs checks the structs of the file.
func (u *unit) buildStructs() error {
	for _, st := range fileStructs(u.file) {
		m, err := u.buildStruct(st)
		if err != nil {
			return err
		}
		u.structs = append(u.structs, m)
	}
	return nil
}

func (u *unit) buildStruct(st *Struct) (*structModel, error) {
	a, err := u.annotations(st.Annotations, "a struct", "factory")
	if err != nil {
		return nil, err
	}
	members, names := st.Members, map[string]bool{}
	var factory *Func // Checked after the members, but its name is taken before them.
	if fa := a["factory"]; fa != nil {
		if factory, err = u.structFactory(fa, st); err != nil {
			return nil, err
		}
		members, names[factory.Name] = append(slices.Clip(members), &Member{Func: factory}), true
	}
	m := &structModel{name: st.Name, st: st}
	for _, member := range members {
		keyword, pos := member.keyword()
		name := ""
		switch {
		case member.Var != nil:
			v := member.Var
			a, err := u.annotations(v.Annotations, "a struct var", "shader")
			if err != nil {
				return nil, err
			}
			if sh := a["shader"]; sh != nil && (len(sh.Args) != 1 || sh.Args[0].Value != `"skip"`) {
				return nil, u.errorAt(sh.Pos, len(sh.Name)+1, "Annotation @shader takes one argument on a struct var: \"skip\".",
					"@shader(\"skip\") leaves the var out of the struct that shaders see, e.g. for a var of a type that shaders can't take.")
			}
			if v.Property != nil {
				return nil, u.errorAt(v.Pos, 3, fmt.Sprintf("Struct %s's var %s can't be a property.", st.Name, v.Name),
					"Struct vars are plain fields. To compute a value, write a func, e.g. \"@const func ...\".")
			}
			if init := v.Init; init != nil && init.Block == nil && (strings.HasPrefix(init.Expr, "$") || strings.HasPrefix(init.Expr, "%")) {
				return nil, u.errorAt(init.Pos, len(init.Expr), "A struct var can't have a node path.", "Only @onready vars of nodes get nodes by their paths.")
			}
			t, err := u.resolve(v.Type, false)
			if err != nil {
				return nil, err
			}
			if err := u.structType(t, v.Type, st.Name, "a var"); err != nil {
				return nil, err
			}
			if t.strukt != nil && t.strukt.name == st.Name {
				return nil, u.errorAt(v.Type.Pos, len(v.Type.Name), fmt.Sprintf("Struct %s can't contain itself.", st.Name),
					"A struct holds its fields by value. Use a class instead, which can refer to itself through a Gd.")
			}
			if err := u.enumShorthand(t, v.Init); err != nil {
				return nil, err
			}
			m.fields = append(m.fields, &varModel{v: v, t: t})
			name = v.Name
		case member.Func != nil:
			f := member.Func
			if f == factory {
				delete(names, f.Name)
			}
			if _, err := u.annotations(f.Annotations, "a struct func", "const", "private", "static"); err != nil {
				return nil, err
			}
			if f.Body == nil {
				return nil, u.errorAt(f.Pos, 4, fmt.Sprintf("Struct %s's func %s needs a body.", st.Name, f.Name), "Structs define their funcs.")
			}
			fm, err := u.buildFunc(f, st.Name, false)
			if err != nil {
				return nil, err
			}
			for i, p := range f.Params {
				if err := u.structType(fm.params[i], p.Type, st.Name, "a func parameter"); err != nil {
					return nil, err
				}
			}
			if err := u.structType(fm.ret, f.Return, st.Name, "a func"); err != nil {
				return nil, err
			}
			m.funcs = append(m.funcs, fm)
			name = f.Name
		case member.Code != nil && !member.Code.Shader:
			a, err := u.annotations(member.Code.Annotations, "a "+keyword+" block", "global")
			if err != nil {
				return nil, err
			}
			if a["global"] != nil {
				m.globals = append(m.globals, member.Code)
			} else {
				m.codes = append(m.codes, member.Code)
			}
			continue
		default:
			return nil, u.errorAt(pos, len(keyword), fmt.Sprintf("Structs can't contain %s.", map[string]string{"ctor": "a ctor", "dtor": "a dtor",
				"on": "on blocks", "enum": "enums", "import": "imports", "noimport": "imports", "signal": "signals", "shader": "shaders or shader blocks"}[keyword]),
				"Structs contain vars, funcs, and decl and impl blocks.")
		}
		if strings.HasPrefix(name, "_gdpp_") {
			return nil, u.errorAt(pos, len(keyword), "Names that start with _gdpp_ are reserved for generated code.", "")
		}
		if err := u.unique(names, pos, keyword, name); err != nil {
			return nil, err
		}
	}
	return m, nil
}

// structFactory returns the @static func that the @factory a of struct st declares: it returns a new struct, and
// takes the values of its fields, in order, which default to their initial values. It's named create, or as a's
// argument says.
func (u *unit) structFactory(a *Annotation, st *Struct) (*Func, error) {
	name := "create"
	if len(a.Args) > 1 {
		return nil, u.errorAt(a.Args[1].Pos, len(a.Args[1].Value), "Annotation @factory takes at most one name on a struct: for create.", "")
	}
	if len(a.Args) == 1 {
		arg := a.Args[0]
		if !isString(arg.Value) {
			return nil, u.errorAt(arg.Pos, len(arg.Value), "Annotation @factory takes names as strings.", "E.g. \"@factory(\\\"create\\\")\".")
		}
		var err error
		if name, err = u.argValue(arg); err != nil {
			return nil, err
		}
		if !identRegexp.MatchString(name) {
			return nil, u.errorAt(arg.Pos, len(arg.Value), fmt.Sprintf("The function name %q isn't valid.", name), "Give a name, or no argument for create.")
		}
	}
	var params []*Param
	body := " " + st.Name + " result;"
	for _, member := range st.Members {
		v := member.Var
		if v == nil {
			continue
		}
		// The default is the field of a new struct, since an initial value may use other fields.
		params = append(params, &Param{Pos: v.Pos, Name: v.Name, Type: v.Type, Default: &Default{Pos: v.Pos, Expr: st.Name + "{}." + v.Name, Generated: true}})
		body += fmt.Sprintf(" result.%s = %s;", v.Name, v.Name)
	}
	doc := fmt.Sprintf("Returns a new %s: a [Dictionary] of its fields, and of [Callable]s of its functions. It takes the values of the fields, in order. A field without an argument gets its initial value.", st.Name)
	return &Func{Pos: a.Pos, Doc: &Doc{Pos: a.Pos, Text: doc}, Annotations: []*Annotation{{Pos: a.Pos, Name: "static"}}, Name: name, Params: params,
		Return: &Type{Pos: a.Pos, Name: st.Name}, Body: &Block{Pos: a.Pos, TextPos: a.Pos, Text: body + " return result; ", Generated: true}}, nil
}

// structType reports t, which typ names, if a member of struct owner, what, can't have it: the struct converts every
// value of its fields and funcs to and from a Variant.
func (u *unit) structType(t *gtype, typ *Type, owner, what string) error {
	if t.async == nil && !t.weak && t.gpu == "" {
		return nil
	}
	return u.errorAt(typ.Pos, len(typ.Name), fmt.Sprintf("Struct %s can't have %s of type %s.", owner, what, typeString(typ)),
		"Structs hold values that convert to and from a Variant. Async, Weak and GpuArray values don't.")
}

// structDecl writes the definition of struct s, and its bindings.
func (u *unit) structDecl(w *writer, s *structModel) {
	w.ln("")
	w.ln("#define This %s", s.name)
	w.ln("struct %s {", s.name)
	for _, v := range s.fields {
		switch init := v.v.Init; {
		case init == nil:
			w.ln("\t%s %s{};", v.t.cpp, v.v.Name)
		case init.Block != nil:
			w.block(init.Block, fmt.Sprintf("\t%s %s = [&]() -> %s {", v.t.cpp, v.v.Name, v.t.cpp), "}();", assertValue)
		default:
			w.user(init.Pos, init.Origin, fmt.Sprintf("\t%s %s = ", v.t.cpp, v.v.Name), init.Expr, ";", assertValue)
		}
	}
	if len(s.funcs) > 0 {
		w.ln("")
	}
	for _, f := range s.funcs {
		decl := withSpace(f.ret.cpp) + f.f.Name + "(" + declParams(f) + ")"
		if f.static {
			decl = "static " + decl
		}
		if f.isConst {
			decl += " const"
		}
		w.ln("\t%s;", decl)
	}
	w.ln("")
	w.ln("\toperator Variant() const { return _gdpp_to_dictionary(); }")
	w.ln("\t// The Dictionary of the fields, which scenes and RPCs use.")
	w.ln("\tDictionary _gdpp_fields() const;")
	w.ln("\t// The Dictionary of the fields, and of Callables of the funcs, which share a copy of the struct.")
	w.ln("\tDictionary _gdpp_to_dictionary() const;")
	w.ln("\t// The struct with the fields of a Dictionary, and the default values of the others.")
	w.ln("\tstatic %s _gdpp_from(const Variant &p_value);", s.name)
	if len(s.statics()) > 0 {
		w.ln("\t// Binds the @static funcs to the class that scripts see.")
		w.ln("\tstatic void _gdpp_bind_statics();")
	}
	if g, problem := u.gpuStructOf(s.name); problem == "" {
		w.ln("\t// Its name and the vars that shaders see, for GpuArray and shaders' parameters.")
		for _, m := range gpuStructMembers(g) {
			w.ln("\t%s", m)
		}
	}
	var private []string
	for _, f := range s.funcs {
		for i, p := range f.f.Params {
			if p.Default != nil {
				private = append(private, fmt.Sprintf("static %s%s();", withSpace(f.params[i].cpp), defaultName(f, p)))
			}
		}
	}
	if len(private) > 0 {
		w.ln("")
		w.ln("private:")
		for _, d := range private {
			w.ln("\t%s", d)
		}
	}
	for _, code := range s.codes {
		if code.Decl {
			w.ln("")
			w.ln("private:")
			w.block(code.Body, "", "", assertAny)
		}
	}
	w.ln("};")
	w.ln("#undef This")
	w.ln("GDPP_STRUCT(%s)", s.name)
	if len(s.statics()) > 0 {
		w.ln("")
		w.ln("// The class %s that scripts see: it holds the struct's @static funcs, and has no objects.", s.name)
		w.ln("namespace _gdpp_statics {")
		w.ln("class %s : public Object {", s.name)
		w.ln("\tGDCLASS(%s, Object)", s.name)
		w.ln("")
		w.ln("protected:")
		w.ln("\tstatic void _bind_methods() { ::godot::%s::_gdpp_bind_statics(); }", s.name)
		w.ln("};")
		w.ln("} // namespace _gdpp_statics")
	}
}

// structDefs writes the definitions of struct s's funcs and conversions, and its impl blocks.
func (u *unit) structDefs(w *writer, s *structModel) {
	c := &classModel{name: s.name} // What qualified and defaultDefs need.
	w.ln("")
	w.ln("#define This %s", s.name)
	for _, f := range s.funcs {
		defaultDefs(w, c, f)
		w.ln("")
		w.ln("%s {", qualified(c, f.ret.cpp, f.f.Name, params(nil, f.params, f.f.Params), f.isConst))
		w.static = f.static
		w.block(f.f.Body, "", "", assertFor(f.ret.void))
		w.static = false
		w.ln("}")
	}
	// value returns the field v as a Variant, a nested struct with its funcs' Callables if callables.
	value := func(v *varModel, callables bool) string {
		switch {
		case v.t.enum != nil:
			return "static_cast<int64_t>(" + v.v.Name + ")"
		case v.t.strukt != nil && callables:
			return v.v.Name + "._gdpp_to_dictionary()"
		case v.t.strukt != nil:
			return v.v.Name + "._gdpp_fields()"
		}
		return v.v.Name
	}
	for _, callables := range []bool{false, true} {
		w.ln("")
		w.ln("Dictionary %s::%s() const {", s.name, map[bool]string{false: "_gdpp_fields", true: "_gdpp_to_dictionary"}[callables])
		w.ln("\tDictionary result;")
		for _, v := range s.fields {
			w.ln("\tresult[%q] = %s;", v.v.Name, value(v, callables))
		}
		exposed := false
		for _, f := range s.funcs {
			if callables && f.exposed() {
				if !exposed {
					w.ln("\tauto self = std::make_shared<%s>(*this);", s.name)
					exposed = true
				}
				w.ln("\tresult[%q] = gdpp::struct_callable(self, &%s::%s);", f.f.Name, s.name, f.f.Name)
			}
		}
		w.ln("\treturn result;")
		w.ln("}")
	}
	var keys []string
	for _, v := range s.fields {
		keys = append(keys, fmt.Sprintf("%q", v.v.Name))
	}
	for _, f := range s.funcs {
		if f.exposed() {
			keys = append(keys, fmt.Sprintf("%q", f.f.Name))
		}
	}
	w.ln("")
	w.ln("%s %s::_gdpp_from(const Variant &p_value) {", s.name, s.name)
	w.ln("\tDictionary dict = gdpp::struct_dictionary(p_value, %q, { %s });", s.name, strings.Join(keys, ", "))
	w.ln("\t%s result;", s.name)
	for _, v := range s.fields {
		w.ln("\tgdpp::struct_field(dict, %q, result.%s, %q);", v.v.Name, v.v.Name, s.name)
	}
	w.ln("\treturn result;")
	w.ln("}")
	if statics := s.statics(); len(statics) > 0 {
		w.ln("")
		w.ln("void %s::_gdpp_bind_statics() {", s.name)
		for _, f := range statics {
			ref := fmt.Sprintf("&%s::%s", s.name, f.f.Name)
			if f.trampolined() { // Scripts see enums as ints, like in the struct's Dictionary.
				var ps, args []string
				for i, t := range f.params {
					name := f.f.Params[i].Name
					if t.enum != nil {
						ps, args = append(ps, "int64_t "+name), append(args, fmt.Sprintf("static_cast<%s>(%s)", t.cpp, name))
					} else {
						ps, args = append(ps, withSpace(t.param())+name), append(args, name)
					}
				}
				ret, call := f.ret.cpp, fmt.Sprintf("%s::%s(%s)", s.name, f.f.Name, strings.Join(args, ", "))
				if f.ret.enum != nil {
					ret, call = "int64_t", "static_cast<int64_t>("+call+")"
				}
				ref = fmt.Sprintf("+[](%s) -> %s { return %s; }", strings.Join(ps, ", "), ret, call)
			}
			w.ln("\tClassDB::bind_static_method(%q, %s, %s%s);", s.name, method(f.f.Name, paramNames(f.f.Params)...), ref, defvals(f))
		}
		w.ln("}")
	}
	for _, code := range s.codes {
		if code.Impl {
			w.ln("")
			w.block(code.Body, "", "", assertAny)
		}
	}
	w.ln("")
	w.ln("#undef This")
}
