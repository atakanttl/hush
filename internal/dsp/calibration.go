package dsp

// ChannelCalibration holds per-channel linear trim factors calibrated so that
// each channel at slider position 100% (master 100%) measures -18 LKFS ±1.5 dB
// over a 20 s render with sample peak <= -1 dBFS.
var ChannelCalibration = [NumChannels]float64{
	ChanBrown:    0.813,
	ChanPink:     0.664,
	ChanRain:     0.884,
	ChanWind:     3.89,
	ChanWaves:    2.85,
	ChanDrone:    0.160,
	ChanFire:     0.843,
	ChanThunder:  3.38,
	ChanVinyl:    0.816,
	ChanCrickets: 0.917,
}
