package protocol

// VirtualKey is Suture's cross-platform keyboard key identifier, modeled after
// USB HID / W3C KeyboardEvent codes so Windows VK_* and Linux X11 KeySym/evdev
// map cleanly without losing modifiers or special keys.
type VirtualKey uint16

const (
	KeyUnknown VirtualKey = 0

	// Letters
	KeyA VirtualKey = 0x0041
	KeyB VirtualKey = 0x0042
	KeyC VirtualKey = 0x0043
	KeyD VirtualKey = 0x0044
	KeyE VirtualKey = 0x0045
	KeyF VirtualKey = 0x0046
	KeyG VirtualKey = 0x0047
	KeyH VirtualKey = 0x0048
	KeyI VirtualKey = 0x0049
	KeyJ VirtualKey = 0x004A
	KeyK VirtualKey = 0x004B
	KeyL VirtualKey = 0x004C
	KeyM VirtualKey = 0x004D
	KeyN VirtualKey = 0x004E
	KeyO VirtualKey = 0x004F
	KeyP VirtualKey = 0x0050
	KeyQ VirtualKey = 0x0051
	KeyR VirtualKey = 0x0052
	KeyS VirtualKey = 0x0053
	KeyT VirtualKey = 0x0054
	KeyU VirtualKey = 0x0055
	KeyV VirtualKey = 0x0056
	KeyW VirtualKey = 0x0057
	KeyX VirtualKey = 0x0058
	KeyY VirtualKey = 0x0059
	KeyZ VirtualKey = 0x005A

	// Digits
	Key0 VirtualKey = 0x0030
	Key1 VirtualKey = 0x0031
	Key2 VirtualKey = 0x0032
	Key3 VirtualKey = 0x0033
	Key4 VirtualKey = 0x0034
	Key5 VirtualKey = 0x0035
	Key6 VirtualKey = 0x0036
	Key7 VirtualKey = 0x0037
	Key8 VirtualKey = 0x0038
	Key9 VirtualKey = 0x0039

	// Control & whitespace
	KeyBackspace VirtualKey = 0x0100
	KeyTab       VirtualKey = 0x0101
	KeyEnter     VirtualKey = 0x0102
	KeyEscape    VirtualKey = 0x0103
	KeySpace     VirtualKey = 0x0104
	KeyDelete    VirtualKey = 0x0105
	KeyInsert    VirtualKey = 0x0106
	KeyHome      VirtualKey = 0x0107
	KeyEnd       VirtualKey = 0x0108
	KeyPageUp    VirtualKey = 0x0109
	KeyPageDown  VirtualKey = 0x010A

	// Arrows
	KeyLeft  VirtualKey = 0x0110
	KeyUp    VirtualKey = 0x0111
	KeyRight VirtualKey = 0x0112
	KeyDown  VirtualKey = 0x0113

	// Modifiers
	KeyShiftLeft   VirtualKey = 0x0120
	KeyShiftRight  VirtualKey = 0x0121
	KeyCtrlLeft    VirtualKey = 0x0122
	KeyCtrlRight   VirtualKey = 0x0123
	KeyAltLeft     VirtualKey = 0x0124
	KeyAltRight    VirtualKey = 0x0125
	KeySuperLeft   VirtualKey = 0x0126
	KeySuperRight  VirtualKey = 0x0127
	KeyCapsLock    VirtualKey = 0x0128
	KeyNumLock     VirtualKey = 0x0129
	KeyScrollLock  VirtualKey = 0x012A
	KeyPrintScreen VirtualKey = 0x012B
	KeyPause       VirtualKey = 0x012C
	KeyMenu        VirtualKey = 0x012D

	// Function keys
	KeyF1  VirtualKey = 0x0130
	KeyF2  VirtualKey = 0x0131
	KeyF3  VirtualKey = 0x0132
	KeyF4  VirtualKey = 0x0133
	KeyF5  VirtualKey = 0x0134
	KeyF6  VirtualKey = 0x0135
	KeyF7  VirtualKey = 0x0136
	KeyF8  VirtualKey = 0x0137
	KeyF9  VirtualKey = 0x0138
	KeyF10 VirtualKey = 0x0139
	KeyF11 VirtualKey = 0x013A
	KeyF12 VirtualKey = 0x013B

	// Punctuation
	KeyMinus        VirtualKey = 0x0140
	KeyEqual        VirtualKey = 0x0141
	KeyBracketLeft  VirtualKey = 0x0142
	KeyBracketRight VirtualKey = 0x0143
	KeyBackslash    VirtualKey = 0x0144
	KeySemicolon    VirtualKey = 0x0145
	KeyQuote        VirtualKey = 0x0146
	KeyGrave        VirtualKey = 0x0147
	KeyComma        VirtualKey = 0x0148
	KeyPeriod       VirtualKey = 0x0149
	KeySlash        VirtualKey = 0x014A
)

// Modifier bitmask flags.
const (
	ModShift uint32 = 1 << iota
	ModCtrl
	ModAlt
	ModSuper
	ModCapsLock
	ModNumLock
)

// Windows VK -> Suture VirtualKey mapping table.
var winVKToKey = map[uint16]VirtualKey{
	0x08: KeyBackspace, 0x09: KeyTab, 0x0D: KeyEnter, 0x1B: KeyEscape, 0x20: KeySpace,
	0x21: KeyPageUp, 0x22: KeyPageDown, 0x23: KeyEnd, 0x24: KeyHome,
	0x25: KeyLeft, 0x26: KeyUp, 0x27: KeyRight, 0x28: KeyDown,
	0x2C: KeyPrintScreen, 0x2D: KeyInsert, 0x2E: KeyDelete,
	0x5B: KeySuperLeft, 0x5C: KeySuperRight, 0x5D: KeyMenu,
	0x70: KeyF1, 0x71: KeyF2, 0x72: KeyF3, 0x73: KeyF4, 0x74: KeyF5, 0x75: KeyF6,
	0x76: KeyF7, 0x77: KeyF8, 0x78: KeyF9, 0x79: KeyF10, 0x7A: KeyF11, 0x7B: KeyF12,
	0x90: KeyNumLock, 0x91: KeyScrollLock, 0x14: KeyCapsLock, 0x13: KeyPause,
	0xA0: KeyShiftLeft, 0xA1: KeyShiftRight, 0x10: KeyShiftLeft,
	0xA2: KeyCtrlLeft, 0xA3: KeyCtrlRight, 0x11: KeyCtrlLeft,
	0xA4: KeyAltLeft, 0xA5: KeyAltRight, 0x12: KeyAltLeft,
	0xBA: KeySemicolon, 0xBB: KeyEqual, 0xBC: KeyComma, 0xBD: KeyMinus,
	0xBE: KeyPeriod, 0xBF: KeySlash, 0xC0: KeyGrave,
	0xDB: KeyBracketLeft, 0xDC: KeyBackslash, 0xDD: KeyBracketRight, 0xDE: KeyQuote,
}

var keyToWinVK = map[VirtualKey]uint16{}

// X11 KeySym -> Suture VirtualKey mapping table.
var x11KeySymToKey = map[uint32]VirtualKey{
	0xFF08: KeyBackspace, 0xFF09: KeyTab, 0xFF0D: KeyEnter, 0xFF1B: KeyEscape, 0x0020: KeySpace,
	0xFF55: KeyPageUp, 0xFF56: KeyPageDown, 0xFF57: KeyEnd, 0xFF50: KeyHome,
	0xFF51: KeyLeft, 0xFF52: KeyUp, 0xFF53: KeyRight, 0xFF54: KeyDown,
	0xFF61: KeyPrintScreen, 0xFF63: KeyInsert, 0xFFFF: KeyDelete,
	0xFFEB: KeySuperLeft, 0xFFEC: KeySuperRight, 0xFF67: KeyMenu,
	0xFFBE: KeyF1, 0xFFBF: KeyF2, 0xFFC0: KeyF3, 0xFFC1: KeyF4, 0xFFC2: KeyF5, 0xFFC3: KeyF6,
	0xFFC4: KeyF7, 0xFFC5: KeyF8, 0xFFC6: KeyF9, 0xFFC7: KeyF10, 0xFFC8: KeyF11, 0xFFC9: KeyF12,
	0xFF7F: KeyNumLock, 0xFF14: KeyScrollLock, 0xFFE5: KeyCapsLock, 0xFF13: KeyPause,
	0xFFE1: KeyShiftLeft, 0xFFE2: KeyShiftRight,
	0xFFE3: KeyCtrlLeft, 0xFFE4: KeyCtrlRight,
	0xFFE9: KeyAltLeft, 0xFFEA: KeyAltRight,
	0x003B: KeySemicolon, 0x003D: KeyEqual, 0x002C: KeyComma, 0x002D: KeyMinus,
	0x002E: KeyPeriod, 0x002F: KeySlash, 0x0060: KeyGrave,
	0x005B: KeyBracketLeft, 0x005C: KeyBackslash, 0x005D: KeyBracketRight, 0x0027: KeyQuote,
}

var keyToX11KeySym = map[VirtualKey]uint32{}

func init() {
	for vk, k := range winVKToKey {
		if _, exists := keyToWinVK[k]; !exists {
			keyToWinVK[k] = vk
		}
	}
	for ks, k := range x11KeySymToKey {
		if _, exists := keyToX11KeySym[k]; !exists {
			keyToX11KeySym[k] = ks
		}
	}
}

// FromWindowsVK translates a Windows Virtual-Key code into Suture's VirtualKey.
func FromWindowsVK(vk uint16) VirtualKey {
	if vk >= '0' && vk <= '9' {
		return VirtualKey(vk)
	}
	if vk >= 'A' && vk <= 'Z' {
		return VirtualKey(vk)
	}
	if k, ok := winVKToKey[vk]; ok {
		return k
	}
	return KeyUnknown
}

// ToWindowsVK translates Suture's VirtualKey into a Windows Virtual-Key code.
func ToWindowsVK(k VirtualKey) uint16 {
	if (k >= Key0 && k <= Key9) || (k >= KeyA && k <= KeyZ) {
		return uint16(k)
	}
	return keyToWinVK[k]
}

// FromX11KeySym translates an X11 KeySym into Suture's VirtualKey.
func FromX11KeySym(ks uint32) VirtualKey {
	if ks >= '0' && ks <= '9' {
		return VirtualKey(ks)
	}
	if ks >= 'a' && ks <= 'z' {
		return VirtualKey(ks - 'a' + 'A')
	}
	if ks >= 'A' && ks <= 'Z' {
		return VirtualKey(ks)
	}
	if k, ok := x11KeySymToKey[ks]; ok {
		return k
	}
	return KeyUnknown
}

// ToX11KeySym translates Suture's VirtualKey into an X11 KeySym.
func ToX11KeySym(k VirtualKey) uint32 {
	if k >= Key0 && k <= Key9 {
		return uint32(k)
	}
	if k >= KeyA && k <= KeyZ {
		return uint32(k - KeyA + 'a')
	}
	return keyToX11KeySym[k]
}
