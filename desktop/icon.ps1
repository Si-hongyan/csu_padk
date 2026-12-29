$ErrorActionPreference="Stop"
Set-Location $PSScriptRoot
Add-Type -AssemblyName System.Drawing
$bmp=[Drawing.Bitmap]::new(128,128)
$g=[Drawing.Graphics]::FromImage($bmp)
$g.SmoothingMode='AntiAlias'
$p=[Drawing.Drawing2D.GraphicsPath]::new()
$p.AddArc(2,2,55,55,180,90)
$p.AddArc(71,2,55,55,270,90)
$p.AddArc(71,71,55,55,0,90)
$p.AddArc(2,71,55,55,90,90)
$p.CloseFigure()
$g.FillPath([Drawing.Drawing2D.LinearGradientBrush]::new([Drawing.Rectangle]::new(0,0,128,128),[Drawing.Color]::FromArgb(54,147,255),[Drawing.Color]::FromArgb(16,71,201),45),$p)
$pen=[Drawing.Pen]::new([Drawing.Color]::White,7)
$pen.StartCap=$pen.EndCap='Round'
$pen.LineJoin='Round'
$g.DrawRectangle($pen,26,33,76,68)
$g.DrawLine($pen,26,54,102,54)
$g.DrawLine($pen,46,24,46,40)
$g.DrawLine($pen,82,24,82,40)
$g.DrawLines($pen,[Drawing.Point[]]@([Drawing.Point]::new(48,77),[Drawing.Point]::new(59,87),[Drawing.Point]::new(80,67)))
$m=[IO.MemoryStream]::new()
$bmp.Save($m,[Drawing.Imaging.ImageFormat]::Png)
$w=[IO.BinaryWriter]::new([IO.File]::Create("$pwd\app.ico"))
$w.Write([byte[]](0,0,1,0,1,0,128,128,0,0,1,0,32,0))
$w.Write([int]$m.Length)
$w.Write([int]22)
$w.Write($m.ToArray())
$w.Dispose()
$bmp.Dispose()
$g.Dispose()
windres -i app.rc -O coff -o app_windows_amd64.syso
