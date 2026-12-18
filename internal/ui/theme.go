package ui

import (
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/theme"
)

// sutureTheme pairs Lobe MyGo's crisp, lag-free GPU components with Onevra's
// signature warm neutral & terracotta color palette (both Light and Dark).
var sutureTheme = newSutureThemeConfig()

func newSutureThemeConfig() *theme.Config {
	// Light: warm alabaster paper surfaces + terracotta accent (#bd481b)
	light := *theme.Light()
	accentL := ui.Hex("#bd481b")
	black := ui.RGB(0, 0, 0)
	white := ui.RGB(255, 255, 255)

	light.BgBase = ui.Hex("#fcfbf9")
	light.BgContainer = ui.Hex("#fcfbf9")
	light.BgContainerSecondary = ui.Hex("#f6f4ef")
	light.BgLayout = ui.Hex("#f5f2ec")
	light.BgElevated = ui.Hex("#fefefd")
	light.Border = ui.Hex("#deded5")
	light.BorderSecondary = ui.Hex("#e8e5dc")
	light.Text = ui.Hex("#33332f")
	light.TextSecondary = ui.Hex("#72726a")
	light.TextTertiary = ui.Hex("#94948a")
	light.Fill = ui.Hex("#e5e2da")
	light.FillSecondary = ui.Hex("#eceae4")
	light.FillTertiary = ui.Hex("#f2efe9")
	light.FillQuaternary = ui.Hex("#f7f5f0")
	light.BgTextHover = ui.Hex("#eceae4")
	light.BgTextActive = ui.Hex("#e2dfd8")

	light.Primary = accentL
	light.PrimaryHover = accentL.Mix(black, 0.12)
	light.PrimaryActive = accentL.Mix(black, 0.24)
	light.PrimaryText = accentL
	light.PrimaryTextHover = accentL.Mix(black, 0.12)
	light.PrimaryTextActive = accentL.Mix(black, 0.24)
	light.PrimaryBg = accentL.Alpha(0.10)
	light.PrimaryBgHover = accentL.Alpha(0.16)
	light.PrimaryBorder = accentL.Alpha(0.35)
	light.BgSolid = accentL
	light.BgSolidHover = accentL.Mix(black, 0.12)
	light.BgSolidActive = accentL.Mix(black, 0.24)
	light.TextLightSolid = white

	light.Success = ui.Hex("#059669")
	light.Warning = ui.Hex("#b45309")
	light.Error = ui.Hex("#b4444c")

	// Dark: warm charcoal surfaces + lifted terracotta accent (#ed986e)
	dark := *theme.Dark()
	accentD := ui.Hex("#ed986e")

	dark.BgBase = ui.Hex("#211f1c")
	dark.BgContainer = ui.Hex("#211f1c")
	dark.BgContainerSecondary = ui.Hex("#2b2925")
	dark.BgLayout = ui.Hex("#262420")
	dark.BgElevated = ui.Hex("#2f2c27")
	dark.Border = ui.Hex("#504b43")
	dark.BorderSecondary = ui.Hex("#3b3731")
	dark.Text = ui.Hex("#eeeae2")
	dark.TextSecondary = ui.Hex("#bdb6aa")
	dark.TextTertiary = ui.Hex("#8e887d")
	dark.Fill = ui.Hex("#403c36")
	dark.FillSecondary = ui.Hex("#36332e")
	dark.FillTertiary = ui.Hex("#2e2b26")
	dark.FillQuaternary = ui.Hex("#292722")
	dark.BgTextHover = ui.Hex("#36332e")
	dark.BgTextActive = ui.Hex("#403c36")

	dark.Primary = accentD
	dark.PrimaryHover = accentD.Mix(white, 0.12)
	dark.PrimaryActive = accentD.Mix(black, 0.12)
	dark.PrimaryText = accentD
	dark.PrimaryTextHover = accentD.Mix(white, 0.12)
	dark.PrimaryTextActive = accentD.Mix(black, 0.12)
	dark.PrimaryBg = accentD.Alpha(0.14)
	dark.PrimaryBgHover = accentD.Alpha(0.22)
	dark.PrimaryBorder = accentD.Alpha(0.40)
	dark.BgSolid = accentD
	dark.BgSolidHover = accentD.Mix(white, 0.12)
	dark.BgSolidActive = accentD.Mix(black, 0.12)
	dark.TextLightSolid = ui.Hex("#291b14")

	dark.Success = ui.Hex("#79bea1")
	dark.Warning = ui.Hex("#e6b567")
	dark.Error = ui.Hex("#e58f95")

	return theme.NewConfig(light, dark)
}
