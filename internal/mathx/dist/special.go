// Copyright 2026 doguhanniltextra
// SPDX-License-Identifier: Apache-2.0

package dist

import "math"

const (
	specialMaxIter = 200
	specialEps     = 3e-14
	specialTiny    = 1e-300
)

// gammaPQ returns the regularized lower incomplete gamma P(a, x) and
// upper incomplete gamma Q(a, x) = 1 - P(a, x) for a > 0, x >= 0.
func gammaPQ(a, x float64) (p, q float64) {
	if x <= 0 {
		return 0, 1
	}
	if x < a+1.0 {
		p = gammaSeries(a, x)
		if p > 1 {
			p = 1
		}
		return p, 1.0 - p
	}
	q = gammaCF(a, x)
	if q > 1 {
		q = 1
	}
	return 1.0 - q, q
}

func gammaSeries(a, x float64) float64 {
	lgammaA, _ := math.Lgamma(a)
	ap := a
	term := 1.0 / a
	sum := term
	for n := 1; n <= specialMaxIter; n++ {
		ap++
		term *= x / ap
		sum += term
		if math.Abs(term) <= math.Abs(sum)*specialEps {
			break
		}
	}
	return sum * math.Exp(-x+a*math.Log(x)-lgammaA)
}

func gammaCF(a, x float64) float64 {
	lgammaA, _ := math.Lgamma(a)
	b := x + 1.0 - a
	c := 1.0 / specialTiny
	d := 1.0 / b
	if math.Abs(d) < specialTiny {
		d = specialTiny
	}
	h := d
	for i := 1; i <= specialMaxIter; i++ {
		an := -float64(i) * (float64(i) - a)
		b += 2.0
		d = an*d + b
		if math.Abs(d) < specialTiny {
			d = specialTiny
		}
		c = b + an/c
		if math.Abs(c) < specialTiny {
			c = specialTiny
		}
		d = 1.0 / d
		del := d * c
		h *= del
		if math.Abs(del-1.0) <= specialEps {
			break
		}
	}
	return math.Exp(-x+a*math.Log(x)-lgammaA) * h
}

// betaInc returns the regularized incomplete beta function I_x(a, b) for
// a > 0, b > 0, and x in [0, 1].
func betaInc(a, b, x float64) float64 {
	if x <= 0 {
		return 0
	}
	if x >= 1 {
		return 1
	}
	la, _ := math.Lgamma(a)
	lb, _ := math.Lgamma(b)
	lab, _ := math.Lgamma(a + b)
	bt := math.Exp(lab - la - lb + a*math.Log(x) + b*math.Log(1.0-x))
	if x < (a+1.0)/(a+b+2.0) {
		return bt * betaCF(a, b, x) / a
	}
	return 1.0 - bt*betaCF(b, a, 1.0-x)/b
}

func betaCF(a, b, x float64) float64 {
	qab := a + b
	qap := a + 1.0
	qam := a - 1.0
	c := 1.0
	d := 1.0 - qab*x/qap
	if math.Abs(d) < specialTiny {
		d = specialTiny
	}
	d = 1.0 / d
	h := d
	for m := 1; m <= specialMaxIter; m++ {
		mf := float64(m)
		m2 := 2.0 * mf

		aa := mf * (b - mf) * x / ((qam + m2) * (a + m2))
		d = 1.0 + aa*d
		if math.Abs(d) < specialTiny {
			d = specialTiny
		}
		c = 1.0 + aa/c
		if math.Abs(c) < specialTiny {
			c = specialTiny
		}
		d = 1.0 / d
		h *= d * c

		aa = -(a + mf) * (qab + mf) * x / ((a + m2) * (qap + m2))
		d = 1.0 + aa*d
		if math.Abs(d) < specialTiny {
			d = specialTiny
		}
		c = 1.0 + aa/c
		if math.Abs(c) < specialTiny {
			c = specialTiny
		}
		d = 1.0 / d
		del := d * c
		h *= del
		if math.Abs(del-1.0) <= specialEps {
			break
		}
	}
	return h
}
