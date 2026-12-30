package tflite

import (
	"math"
	"math/rand/v2"
	"testing"
)

func TestConv2DOverManyChannelsMatchesADirectSum(t *testing.T) {
	const (
		ih, iw, ic = 5, 6, 32
		oc, kh, kw = 6, 3, 3
	)
	r := rand.New(rand.NewPCG(1, 2))
	fill := func(n int) []float32 {
		out := make([]float32, n)
		for i := range out {
			out[i] = float32(r.NormFloat64())
		}
		return out
	}
	x := tf([]int{1, ih, iw, ic}, fill(ih*iw*ic)...)
	w := tf([]int{oc, kh, kw, ic}, fill(oc*kh*kw*ic)...)
	bias := tf([]int{oc}, fill(oc)...)
	y := out()

	p := convParams{samePad: true, strideW: 1, strideH: 1, dilationW: 1, dilationH: 1}
	if err := kernels[OpConv2D](
		&OpDesc{Op: OpConv2D, conv: p},
		[]*Tensor{x, w, bias},
		[]*Tensor{y},
	); err != nil {
		t.Fatal(err)
	}
	shape(t, "conv", y.Shape, []int{1, ih, iw, oc})

	padH, padW := padFor(1, 1, ih, kh, ih), padFor(1, 1, iw, kw, iw)
	for oy := range ih {
		for ox := range iw {
			for f := range oc {
				want := float64(bias.F32[f])
				for ky := range kh {
					for kx := range kw {
						iy, ix := oy-padH+ky, ox-padW+kx
						if iy < 0 || iy >= ih || ix < 0 || ix >= iw {
							continue
						}
						for c := range ic {
							want += float64(
								x.F32[(iy*iw+ix)*ic+c],
							) * float64(
								w.F32[((f*kh+ky)*kw+kx)*ic+c],
							)
						}
					}
				}
				got := y.F32[(oy*iw+ox)*oc+f]
				if math.Abs(float64(got)-want) > 1e-3 {
					t.Fatalf("output (%d,%d) filter %d: %v, want %v", oy, ox, f, got, want)
				}
			}
		}
	}
}

func TestConv2DOverEveryLayoutMatchesADirectSum(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	fill := func(shape ...int) *Tensor {
		v := make([]float32, count(shape))
		for i := range v {
			v[i] = float32(r.NormFloat64())
		}
		return tf(shape, v...)
	}
	at := func(x *Tensor, a, b, c, d int) float64 {
		if b < 0 || b >= x.Shape[1] || c < 0 || c >= x.Shape[2] {
			return 0
		}
		return float64(x.F32[((a*x.Shape[1]+b)*x.Shape[2]+c)*x.Shape[3]+d])
	}
	for _, c := range []struct {
		name   string
		x, w   [4]int
		p      convParams
		noBias bool
	}{
		{"mel", [4]int{1, 1, 1760, 1}, [4]int{7, 1, 512, 1}, convParams{strideW: 160, strideH: 1}, false},
		{"across", [4]int{1, 3, 7, 24}, [4]int{24, 1, 3, 24}, convParams{samePad: true, strideW: 1, strideH: 1}, false},
		{"down", [4]int{1, 5, 3, 24}, [4]int{26, 3, 1, 24}, convParams{strideW: 1, strideH: 1}, true},
		{"one channel", [4]int{1, 6, 9, 1}, [4]int{5, 3, 3, 1}, convParams{samePad: true, strideW: 1, strideH: 1}, false},
		{"batch", [4]int{3, 4, 5, 6}, [4]int{9, 3, 2, 6}, convParams{samePad: true, strideW: 2, strideH: 2}, false},
		{"dilated", [4]int{2, 9, 8, 5}, [4]int{6, 3, 3, 5},
			convParams{samePad: true, strideW: 1, strideH: 1, dilationW: 2, dilationH: 3}, false},
		{"relu", [4]int{1, 4, 5, 8}, [4]int{8, 3, 3, 8},
			convParams{samePad: true, strideW: 1, strideH: 1, act: ActRelu}, false},
		{"strided point", [4]int{1, 5, 5, 8}, [4]int{4, 1, 1, 8}, convParams{strideW: 2, strideH: 2}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := c.p
			p.dilationW, p.dilationH = max(p.dilationW, 1), max(p.dilationH, 1)
			x, w := fill(c.x[:]...), fill(c.w[:]...)
			in := []*Tensor{x, w}
			if !c.noBias {
				in = append(in, fill(c.w[0]))
			}
			y := out()
			if err := kernels[OpConv2D](
				&OpDesc{Op: OpConv2D, conv: p},
				in,
				[]*Tensor{y},
			); err != nil {
				t.Fatal(err)
			}
			oh := outputSize(c.x[1], c.w[1], p.strideH, p.dilationH, p.samePad)
			ow := outputSize(c.x[2], c.w[2], p.strideW, p.dilationW, p.samePad)
			shape(t, "conv", y.Shape, []int{c.x[0], oh, ow, c.w[0]})
			padH, padW := 0, 0
			if p.samePad {
				padH = padFor(p.strideH, p.dilationH, c.x[1], c.w[1], oh)
				padW = padFor(p.strideW, p.dilationW, c.x[2], c.w[2], ow)
			}
			for i, got := range y.F32 {
				f, ox, oy, b := i%c.w[0], i/c.w[0]%ow, i/c.w[0]/ow%oh, i/c.w[0]/ow/oh
				var want float64
				if !c.noBias {
					want = float64(in[2].F32[f])
				}
				for ky := range c.w[1] {
					for kx := range c.w[2] {
						iy, ix := oy*p.strideH-padH+ky*p.dilationH, ox*p.strideW-padW+kx*p.dilationW
						for ch := range c.w[3] {
							want += at(x, b, iy, ix, ch) * at(w, f, ky, kx, ch)
						}
					}
				}
				want = float64(activate(float32(want), p.act))
				if math.Abs(float64(got)-want) > 1e-3 {
					t.Fatalf("batch %d (%d,%d) filter %d: %v, want %v", b, oy, ox, f, got, want)
				}
			}
		})
	}
}

func TestBatchMatMulAdjointsMatchADirectSum(t *testing.T) {
	const batches, m, n, k = 2, 5, 6, 7
	r := rand.New(rand.NewPCG(5, 6))
	fill := func(c int) []float32 {
		out := make([]float32, c)
		for i := range out {
			out[i] = float32(r.NormFloat64())
		}
		return out
	}
	for _, adj := range [][2]bool{{false, false}, {true, false}, {false, true}, {true, true}} {
		adjX, adjY := adj[0], adj[1]
		as, bs := []int{batches, m, k}, []int{batches, k, n}
		if adjX {
			as = []int{batches, k, m}
		}
		if adjY {
			bs = []int{batches, n, k}
		}
		a, b := tf(as, fill(batches*m*k)...), tf(bs, fill(batches*k*n)...)
		y := out()
		o := &OpDesc{adjX: adjX, adjY: adjY}
		if err := kernels[OpBatchMatMul](o, []*Tensor{a, b}, []*Tensor{y}); err != nil {
			t.Fatal(err)
		}
		shape(t, "matmul", y.Shape, []int{batches, m, n})
		for bt := range batches {
			for i := range m {
				for j := range n {
					var want float64
					for p := range k {
						av := a.F32[bt*m*k+i*k+p]
						if adjX {
							av = a.F32[bt*m*k+p*m+i]
						}
						bv := b.F32[bt*k*n+p*n+j]
						if adjY {
							bv = b.F32[bt*k*n+j*k+p]
						}
						want += float64(av) * float64(bv)
					}
					if got := y.F32[bt*m*n+i*n+j]; math.Abs(float64(got)-want) > 1e-4 {
						t.Fatalf("adj %v batch %d (%d,%d): %v, want %v", adj, bt, i, j, got, want)
					}
				}
			}
		}
	}
}

func TestTransposeThreeAxes(t *testing.T) {
	x := tf([]int{2, 3, 4})
	for i := range x.F32 {
		x.F32[i] = float32(i)
	}
	y := out()
	if err := kernels[OpTranspose](
		&OpDesc{},
		[]*Tensor{x, ti([]int{3}, 2, 0, 1)},
		[]*Tensor{y},
	); err != nil {
		t.Fatal(err)
	}
	shape(t, "transpose", y.Shape, []int{4, 2, 3})
	for c := range 4 {
		for a := range 2 {
			for b := range 3 {
				if got, want := y.F32[(c*2+a)*3+b], x.F32[(a*3+b)*4+c]; got != want {
					t.Fatalf("(%d,%d,%d): %v, want %v", c, a, b, got, want)
				}
			}
		}
	}
}

func TestDepthwiseConvMatchesADirectSum(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 8))
	fill := func(n int) []float32 {
		out := make([]float32, n)
		for i := range out {
			out[i] = float32(r.NormFloat64())
		}
		return out
	}
	cases := []struct {
		ih, iw, ic, kh, kw, stride, dilation int
		same                                 bool
	}{
		{5, 9, 36, 3, 3, 1, 1, true},
		{1, 20, 36, 1, 7, 1, 1, true},
		{4, 11, 8, 3, 3, 1, 2, true},
		{6, 10, 12, 3, 3, 1, 1, false},
		{6, 10, 12, 3, 3, 2, 1, true},
	}
	for _, tc := range cases {
		x := tf([]int{1, tc.ih, tc.iw, tc.ic}, fill(tc.ih*tc.iw*tc.ic)...)
		w := tf([]int{1, tc.kh, tc.kw, tc.ic}, fill(tc.kh*tc.kw*tc.ic)...)
		bias := tf([]int{tc.ic}, fill(tc.ic)...)
		y := out()
		p := convParams{
			samePad: tc.same, strideW: tc.stride, strideH: tc.stride,
			dilationW: tc.dilation, dilationH: tc.dilation,
		}
		if err := kernels[OpDepthwiseConv](
			&OpDesc{conv: p},
			[]*Tensor{x, w, bias},
			[]*Tensor{y},
		); err != nil {
			t.Fatal(err)
		}
		oh, ow := y.Shape[1], y.Shape[2]
		padH, padW := 0, 0
		if tc.same {
			padH = padFor(tc.stride, tc.dilation, tc.ih, tc.kh, oh)
			padW = padFor(tc.stride, tc.dilation, tc.iw, tc.kw, ow)
		}
		for oy := range oh {
			for ox := range ow {
				for c := range tc.ic {
					want := float64(bias.F32[c])
					for ky := range tc.kh {
						for kx := range tc.kw {
							iy := oy*tc.stride - padH + ky*tc.dilation
							ix := ox*tc.stride - padW + kx*tc.dilation
							if iy < 0 || iy >= tc.ih || ix < 0 || ix >= tc.iw {
								continue
							}
							want += float64(x.F32[(iy*tc.iw+ix)*tc.ic+c]) *
								float64(w.F32[(ky*tc.kw+kx)*tc.ic+c])
						}
					}
					if got := y.F32[(oy*ow+ox)*tc.ic+c]; math.Abs(float64(got)-want) > 1e-4 {
						t.Fatalf("%+v (%d,%d,%d): %v, want %v", tc, oy, ox, c, got, want)
					}
				}
			}
		}
	}
}

func TestPointwiseConvMatchesADirectSum(t *testing.T) {
	const pixels, ic, oc = 7, 13, 6
	r := rand.New(rand.NewPCG(3, 4))
	fill := func(n int) []float32 {
		out := make([]float32, n)
		for i := range out {
			out[i] = float32(r.NormFloat64())
		}
		return out
	}
	x := tf([]int{1, 1, pixels, ic}, fill(pixels*ic)...)
	w := tf([]int{oc, 1, 1, ic}, fill(oc*ic)...)
	bias := tf([]int{oc}, fill(oc)...)
	y := out()

	p := convParams{strideW: 1, strideH: 1, dilationW: 1, dilationH: 1}
	if err := kernels[OpConv2D](&OpDesc{conv: p}, []*Tensor{x, w, bias}, []*Tensor{y}); err != nil {
		t.Fatal(err)
	}
	shape(t, "pointwise", y.Shape, []int{1, 1, pixels, oc})
	for px := range pixels {
		for f := range oc {
			want := float64(bias.F32[f])
			for c := range ic {
				want += float64(x.F32[px*ic+c]) * float64(w.F32[f*ic+c])
			}
			if got := y.F32[px*oc+f]; math.Abs(float64(got)-want) > 1e-4 {
				t.Fatalf("pixel %d filter %d: %v, want %v", px, f, got, want)
			}
		}
	}
}
