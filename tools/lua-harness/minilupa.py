"""
Minimal stand-in for lupa (LuaRuntime) on top of liblua5.4, through ctypes.

Used when the lupa package cannot be installed. Covers only what
harness_bridge.py, e2e_relay.py and e2e_4.py use:
  - LuaRuntime(...).execute(code)
  - LuaRuntime(...).eval(expr) -> number, text, boolean, None, or Lua function /
    table (proxy objects); several values -> tuple
  - Lua function callable from Python with numbers, texts, booleans
  - globals().NAME = value (and reading globals().NAME)
UE4SS ships Lua 5.4: the system 5.4 library is the closest match.
"""
import ctypes
import ctypes.util

_NAMES = ["liblua5.4.so.0", "liblua5.4.so", ctypes.util.find_library("lua5.4") or ""]
_lib = None
for _n in _NAMES:
    if not _n:
        continue
    try:
        _lib = ctypes.CDLL(_n)
        break
    except OSError:
        pass
if _lib is None:
    raise ImportError("liblua5.4 not found")

_L = ctypes.c_void_p
LUA_REGISTRYINDEX = -1001000  # -LUAI_MAXSTACK - 1000 (Lua 5.4)
LUA_MULTRET = -1
T_NIL, T_BOOL, T_LUD, T_NUM, T_STR, T_TABLE, T_FUNC = 0, 1, 2, 3, 4, 5, 6


def _f(name, res, *args):
    fn = getattr(_lib, name)
    fn.restype = res
    fn.argtypes = list(args)
    return fn


luaL_newstate = _f("luaL_newstate", _L)
luaL_openlibs = _f("luaL_openlibs", None, _L)
luaL_loadbufferx = _f("luaL_loadbufferx", ctypes.c_int, _L, ctypes.c_char_p, ctypes.c_size_t,
                      ctypes.c_char_p, ctypes.c_char_p)
lua_pcallk = _f("lua_pcallk", ctypes.c_int, _L, ctypes.c_int, ctypes.c_int, ctypes.c_int,
                ctypes.c_void_p, ctypes.c_void_p)
lua_gettop = _f("lua_gettop", ctypes.c_int, _L)
lua_settop = _f("lua_settop", None, _L, ctypes.c_int)
lua_type = _f("lua_type", ctypes.c_int, _L, ctypes.c_int)
lua_toboolean = _f("lua_toboolean", ctypes.c_int, _L, ctypes.c_int)
lua_isinteger = _f("lua_isinteger", ctypes.c_int, _L, ctypes.c_int)
lua_tointegerx = _f("lua_tointegerx", ctypes.c_longlong, _L, ctypes.c_int, ctypes.c_void_p)
lua_tonumberx = _f("lua_tonumberx", ctypes.c_double, _L, ctypes.c_int, ctypes.c_void_p)
lua_tolstring = _f("lua_tolstring", ctypes.POINTER(ctypes.c_char), _L, ctypes.c_int,
                   ctypes.POINTER(ctypes.c_size_t))
lua_pushnil = _f("lua_pushnil", None, _L)
lua_pushboolean = _f("lua_pushboolean", None, _L, ctypes.c_int)
lua_pushinteger = _f("lua_pushinteger", None, _L, ctypes.c_longlong)
lua_pushnumber = _f("lua_pushnumber", None, _L, ctypes.c_double)
lua_pushlstring = _f("lua_pushlstring", ctypes.c_char_p, _L, ctypes.c_char_p, ctypes.c_size_t)
lua_setglobal = _f("lua_setglobal", None, _L, ctypes.c_char_p)
lua_getglobal = _f("lua_getglobal", ctypes.c_int, _L, ctypes.c_char_p)
lua_rawgeti = _f("lua_rawgeti", ctypes.c_int, _L, ctypes.c_int, ctypes.c_longlong)
luaL_ref = _f("luaL_ref", ctypes.c_int, _L, ctypes.c_int)
luaL_unref = _f("luaL_unref", None, _L, ctypes.c_int, ctypes.c_int)
lua_close = _f("lua_close", None, _L)
_lua_pushvalue = _f("lua_pushvalue", None, _L, ctypes.c_int)


class LuaError(Exception):
    pass


class _Ref:
    """Lua value kept in the registry (function or table)."""

    def __init__(self, rt, ref):
        self._rt, self._ref = rt, ref

    def _push(self):
        lua_rawgeti(self._rt._L, LUA_REGISTRYINDEX, self._ref)

    def __del__(self):
        try:
            if self._rt._L:
                luaL_unref(self._rt._L, LUA_REGISTRYINDEX, self._ref)
        except Exception:
            pass


class LuaFunction(_Ref):
    def __call__(self, *args):
        L = self._rt._L
        base = lua_gettop(L)
        self._push()
        for a in args:
            self._rt._push(a)
        self._rt._pcall(len(args), base)
        return self._rt._collect(base)


class LuaTable(_Ref):
    pass


class _Globals:
    def __init__(self, rt):
        object.__setattr__(self, "_rt", rt)

    def __setattr__(self, name, value):
        rt = self._rt
        rt._push(value)
        lua_setglobal(rt._L, name.encode())

    def __getattr__(self, name):
        rt = self._rt
        base = lua_gettop(rt._L)
        lua_getglobal(rt._L, name.encode())
        return rt._collect(base)


class LuaRuntime:
    def __init__(self, unpack_returned_tuples=True, **_):
        self._L = luaL_newstate()
        if not self._L:
            raise LuaError("luaL_newstate failed")
        luaL_openlibs(self._L)
        self._unpack = unpack_returned_tuples

    # --- stack <-> Python ------------------------------------------------
    def _push(self, v):
        L = self._L
        if v is None:
            lua_pushnil(L)
        elif isinstance(v, bool):
            lua_pushboolean(L, 1 if v else 0)
        elif isinstance(v, int):
            lua_pushinteger(L, v)
        elif isinstance(v, float):
            lua_pushnumber(L, v)
        elif isinstance(v, (str, bytes)):
            b = v.encode("utf-8") if isinstance(v, str) else v
            lua_pushlstring(L, b, len(b))
        elif isinstance(v, _Ref) and v._rt is self:
            v._push()
        else:
            raise TypeError(f"type not supported for Lua: {type(v)}")

    def _to_py(self, idx):
        L = self._L
        t = lua_type(L, idx)
        if t == T_NIL or t == -1:
            return None
        if t == T_BOOL:
            return bool(lua_toboolean(L, idx))
        if t == T_NUM:
            if lua_isinteger(L, idx):
                return lua_tointegerx(L, idx, None)
            return lua_tonumberx(L, idx, None)
        if t == T_STR:
            n = ctypes.c_size_t()
            p = lua_tolstring(L, idx, ctypes.byref(n))
            return ctypes.string_at(p, n.value).decode("utf-8", errors="replace")
        # function, table or other: reference in the registry
        from_idx = idx if idx > 0 else lua_gettop(L) + 1 + idx
        # copy of the value on top, then luaL_ref (which pops it)
        _lua_pushvalue(L, from_idx)
        ref = luaL_ref(L, LUA_REGISTRYINDEX)
        return LuaFunction(self, ref) if t == T_FUNC else LuaTable(self, ref)

    def _collect(self, base):
        """Converts the values above base, then pops them."""
        L = self._L
        top = lua_gettop(L)
        vals = [self._to_py(i) for i in range(base + 1, top + 1)]
        lua_settop(L, base)
        if not vals:
            return None
        if len(vals) == 1:
            return vals[0]
        return tuple(vals) if self._unpack else vals[0]

    def _pcall(self, nargs, base):
        L = self._L
        if lua_pcallk(L, nargs, LUA_MULTRET, 0, None, None) != 0:
            msg = self._to_py(-1)
            lua_settop(L, base)
            raise LuaError(str(msg))

    def _load(self, code, name):
        b = code.encode("utf-8")
        if luaL_loadbufferx(self._L, b, len(b), name.encode("utf-8"), None) != 0:
            msg = self._to_py(-1)
            lua_settop(self._L, lua_gettop(self._L) - 1)
            raise LuaError(str(msg))

    # --- lupa interface ---------------------------------------------------
    def execute(self, code):
        base = lua_gettop(self._L)
        self._load(code, "=execute")
        self._pcall(0, base)
        return self._collect(base)

    def eval(self, expr):
        base = lua_gettop(self._L)
        self._load("return " + expr, "=eval")
        self._pcall(0, base)
        return self._collect(base)

    def globals(self):
        return _Globals(self)

