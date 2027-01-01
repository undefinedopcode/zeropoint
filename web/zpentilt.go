package web

import (
	"math"

	"github.com/undefinedopcode/zeropoint/web/internal/js/libm"
)

// tiltPen fills in how a script's pointer event's pen leans: said as
// tiltX and tiltY it's worked out as azimuthAngle and altitudeAngle, and
// the other way round, as in Chrome.
func tiltPen(init map[string]any) {
	num := func(k string) (float64, bool) { f, ok := init[k].(float64); return f, ok }
	tx, okX := num("tiltX")
	ty, okY := num("tiltY")
	az, okZ := num("azimuthAngle")
	al, okL := num("altitudeAngle")
	switch {
	case (okX || okY) && !okZ && !okL:
		init["azimuthAngle"], init["altitudeAngle"] = penAngles(tx, ty)
	case !okX && !okY && (okZ || okL):
		if !okL {
			al = math.Pi / 2
		}
		init["tiltX"], init["tiltY"] = penTilts(az, al)
	}
}

// penAngles are tilts (degrees) as azimuth and altitude (radians).
func penAngles(tx, ty float64) (azimuth, altitude float64) {
	x, y := tx*(math.Pi/180), ty*(math.Pi/180)
	flat := math.Abs(tx) == 90 || math.Abs(ty) == 90
	switch {
	case tx == 0 && ty > 0:
		azimuth = math.Pi / 2
	case tx == 0 && ty < 0:
		azimuth = 3 * math.Pi / 2
	case tx < 0 && ty == 0:
		azimuth = math.Pi
	case tx == 0 || ty == 0 || flat:
	default:
		if azimuth = libm.Atan2(libm.Tan(y), libm.Tan(x)); azimuth < 0 {
			azimuth += 2 * math.Pi
		}
	}
	switch {
	case flat:
	case tx == 0:
		altitude = math.Pi/2 - math.Abs(y)
	case ty == 0:
		altitude = math.Pi/2 - math.Abs(x)
	default:
		a, b := libm.Tan(x), libm.Tan(y)
		altitude = libm.Atan(1 / math.Sqrt(a*a+b*b))
	}
	return azimuth, altitude
}

// penTilts are azimuth and altitude as tilts, whole degrees.
func penTilts(azimuth, altitude float64) (tx, ty float64) {
	azimuth = math.Mod(azimuth, 2*math.Pi)
	if azimuth < 0 {
		azimuth += 2 * math.Pi
	}
	if altitude > math.Pi/2 {
		altitude = math.Mod(altitude, math.Pi/2)
	}
	if altitude == 0 { // (flat: it points along an axis, or between two)
		side := func(f float64) float64 {
			if math.Abs(f) < 1e-9 {
				return 0
			}
			return math.Copysign(90, f)
		}
		return side(math.Cos(azimuth)), side(math.Sin(azimuth))
	}
	deg := func(f float64) float64 { return math.Round(libm.Atan(f/libm.Tan(altitude))*180/math.Pi) + 0 }
	return deg(math.Cos(azimuth)), deg(math.Sin(azimuth))
}
