package mic

// Leveler does for endless sound what Boost does for a clip: it removes hum and raises quiet sound.
// It turns the gain down at once and up slowly.
type Leveler struct {
	hp   highPass
	gain int32 // with gainBits after the point; 0 at the start
	y    []int32
}

// Next levels the following samples, in place.
func (l *Leveler) Next(x []int16) {
	l.y = l.y[:0]
	var peak int32
	for _, v := range x {
		f := l.hp.next(v)
		l.y = append(l.y, f)
		peak = max(peak, abs(f))
	}
	want := gainFor(peak >> sampleBits)
	g := l.gain
	if g == 0 {
		g = want
	}
	l.gain = min(want, g+g/7) // up to 15% more per call
	const ramp = Rate / 100   // change over 10 ms: no click
	step := (l.gain - g) / ramp
	for i, v := range l.y {
		if i < ramp {
			g += step
		} else {
			g = l.gain
		}
		x[i] = amplify(v, g)
	}
}

// ULaw packs samples into 8 bits each (G.711).
func ULaw(x []int16) []byte {
	out := make([]byte, len(x))
	for i, s := range x {
		v, sign := int(s), byte(0)
		if v < 0 {
			v, sign = -v, 0x80
		}
		v = min(v, 32635) + 132
		exp := 7
		for m := 0x4000; exp > 0 && v&m == 0; m >>= 1 {
			exp--
		}
		out[i] = ^(sign | byte(exp<<4) | byte(v>>(exp+3)&15))
	}
	return out
}
