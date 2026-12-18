//go:build windows

package main

import (
	"encoding/base64"
	"encoding/binary"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

func encodePowerShellUTF16LE(script string) string {
	u16 := utf16.Encode([]rune(script))
	b := make([]byte, len(u16)*2)
	for i, v := range u16 {
		binary.LittleEndian.PutUint16(b[i*2:], v)
	}
	return base64.StdEncoding.EncodeToString(b)
}

var firstURLPattern = regexp.MustCompile(`https?://[^\s<>"]+`)

const windowsWPFMessageScript = `
$ErrorActionPreference = "Stop"
Add-Type -AssemblyName PresentationFramework
Add-Type -AssemblyName PresentationCore
Add-Type -AssemblyName WindowsBase

$titleText = [Environment]::GetEnvironmentVariable("LANCAST_MSG_TITLE")
$bodyText  = [Environment]::GetEnvironmentVariable("LANCAST_MSG_BODY")
$linkUrl   = [Environment]::GetEnvironmentVariable("LANCAST_MSG_URL")
$sentTime  = [Environment]::GetEnvironmentVariable("LANCAST_MSG_TIME")

if ([string]::IsNullOrWhiteSpace($titleText)) { $titleText = "ÖĞRETMENDEN MESAJ VAR" }

[xml]$xaml = @'
<Window xmlns="http://schemas.microsoft.com/winfx/2006/xaml/presentation"
        xmlns:x="http://schemas.microsoft.com/winfx/2006/xaml"
        Title="Öğretmenden Mesaj Var"
        Width="560"
        SizeToContent="Height"
        MaxHeight="680"
        WindowStartupLocation="CenterScreen"
        WindowStyle="None"
        AllowsTransparency="True"
        Background="Transparent"
        Topmost="True"
        ResizeMode="NoResize"
        ShowInTaskbar="True">
  <Border Margin="14" CornerRadius="16" Background="#111827" BorderBrush="#3B82F6" BorderThickness="1.5">
    <Border.Effect>
      <DropShadowEffect BlurRadius="26" ShadowDepth="6" Opacity="0.65" Color="#000000"/>
    </Border.Effect>
    <Grid>
      <Grid.RowDefinitions>
        <RowDefinition Height="Auto"/>
        <RowDefinition Height="*"/>
        <RowDefinition Height="Auto"/>
      </Grid.RowDefinitions>

      <!-- Gradient Header Banner -->
      <Border x:Name="HeaderBar" Grid.Row="0" CornerRadius="14,14,0,0" Padding="20,16" Cursor="SizeAll">
        <Border.Background>
          <LinearGradientBrush StartPoint="0,0" EndPoint="1,0">
            <GradientStop Color="#2563EB" Offset="0.0"/>
            <GradientStop Color="#0891B2" Offset="1.0"/>
          </LinearGradientBrush>
        </Border.Background>
        <DockPanel LastChildFill="True">
          <Border DockPanel.Dock="Left" Width="40" Height="40" CornerRadius="20" Background="#26FFFFFF" Margin="0,0,14,0">
            <TextBlock Text="✉" FontSize="20" Foreground="White" HorizontalAlignment="Center" VerticalAlignment="Center"/>
          </Border>
          <Border DockPanel.Dock="Right" Background="#33000000" CornerRadius="10" Padding="10,4" VerticalAlignment="Center">
            <TextBlock x:Name="TxtTime" Foreground="#E0F2FE" FontFamily="Segoe UI" FontSize="12" FontWeight="SemiBold"/>
          </Border>
          <StackPanel VerticalAlignment="Center">
            <TextBlock x:Name="TxtTitle" Text="ÖĞRETMENDEN MESAJ VAR" Foreground="White" FontFamily="Segoe UI" FontSize="16" FontWeight="Bold"/>
            <TextBlock Text="Bilişim Sınıfı Duyurusu" Foreground="#DBEAFE" FontFamily="Segoe UI" FontSize="12" Margin="0,2,0,0"/>
          </StackPanel>
        </DockPanel>
      </Border>

      <!-- Content Body -->
      <StackPanel Grid.Row="1" Margin="22,20,22,12">
        <Border x:Name="BodyCard" Background="#0B1120" BorderBrush="#2D3B4E" BorderThickness="1" CornerRadius="10" Padding="16">
          <ScrollViewer MaxHeight="280" VerticalScrollBarVisibility="Auto">
            <TextBlock x:Name="TxtBody" Foreground="#F8FAFC" FontFamily="Segoe UI" FontSize="16" LineHeight="24" TextWrapping="Wrap"/>
          </ScrollViewer>
        </Border>

        <!-- Optional Clickable Link Card -->
        <Border x:Name="LinkCard" Visibility="Collapsed" Margin="0,14,0,0" Background="#172554" BorderBrush="#3B82F6" BorderThickness="1" CornerRadius="10" Padding="14,12">
          <DockPanel LastChildFill="True">
            <Button x:Name="BtnOpenLink" DockPanel.Dock="Right" Content="Bağlantıyı Aç ↗"
                    Background="#3B82F6" Foreground="White" BorderThickness="0"
                    Padding="14,8" FontFamily="Segoe UI" FontSize="13" FontWeight="SemiBold"
                    Cursor="Hand" Margin="12,0,0,0" VerticalAlignment="Center">
              <Button.Template>
                <ControlTemplate TargetType="Button">
                  <Border Background="{TemplateBinding Background}" CornerRadius="8" Padding="{TemplateBinding Padding}">
                    <ContentPresenter HorizontalAlignment="Center" VerticalAlignment="Center"/>
                  </Border>
                </ControlTemplate>
              </Button.Template>
            </Button>
            <StackPanel VerticalAlignment="Center">
              <TextBlock Text="PAYLAŞILAN BAĞLANTI" Foreground="#93C5FD" FontFamily="Segoe UI" FontSize="10" FontWeight="Bold"/>
              <TextBlock x:Name="TxtLink" Foreground="#EFF6FF" FontFamily="Consolas" FontSize="13" TextTrimming="CharacterEllipsis" Margin="0,3,0,0"/>
            </StackPanel>
          </DockPanel>
        </Border>
      </StackPanel>

      <!-- Footer -->
      <Border Grid.Row="2" Padding="22,10,22,18">
        <DockPanel LastChildFill="False">
          <Button x:Name="BtnClose" DockPanel.Dock="Right" Content="Okudum / Kapat"
                  Background="#1E293B" Foreground="#F8FAFC" BorderBrush="#475569" BorderThickness="1"
                  Padding="22,10" FontFamily="Segoe UI" FontSize="14" FontWeight="SemiBold" Cursor="Hand" IsDefault="True" IsCancel="True">
            <Button.Template>
              <ControlTemplate TargetType="Button">
                <Border Background="{TemplateBinding Background}" BorderBrush="{TemplateBinding BorderBrush}" BorderThickness="{TemplateBinding BorderThickness}" CornerRadius="8" Padding="{TemplateBinding Padding}">
                  <ContentPresenter HorizontalAlignment="Center" VerticalAlignment="Center"/>
                </Border>
              </ControlTemplate>
            </Button.Template>
          </Button>
        </DockPanel>
      </Border>
    </Grid>
  </Border>
</Window>
'@

$reader = New-Object System.Xml.XmlNodeReader $xaml
$window = [Windows.Markup.XamlReader]::Load($reader)

$headerBar   = $window.FindName("HeaderBar")
$txtTitle    = $window.FindName("TxtTitle")
$txtTime     = $window.FindName("TxtTime")
$bodyCard    = $window.FindName("BodyCard")
$txtBody     = $window.FindName("TxtBody")
$linkCard    = $window.FindName("LinkCard")
$txtLink     = $window.FindName("TxtLink")
$btnOpenLink = $window.FindName("BtnOpenLink")
$btnClose    = $window.FindName("BtnClose")

$txtTitle.Text = $titleText
$txtTime.Text  = $sentTime

if ([string]::IsNullOrWhiteSpace($bodyText)) {
    $bodyCard.Visibility = "Collapsed"
} else {
    $txtBody.Text = $bodyText
}

if (-not [string]::IsNullOrWhiteSpace($linkUrl)) {
    $linkCard.Visibility = "Visible"
    $txtLink.Text = $linkUrl
    $btnOpenLink.Add_Click({
        try { Start-Process $linkUrl } catch {}
    })
}

$headerBar.Add_MouseLeftButtonDown({
    try { $window.DragMove() } catch {}
})

$btnClose.Add_Click({ $window.Close() })

$window.Add_Loaded({
    try { [System.Media.SystemSounds]::Asterisk.Play() } catch {}
    $window.Activate() | Out-Null
    $window.Focus() | Out-Null
})

$window.ShowDialog() | Out-Null
`

func showDesktopMessage(title, message, link string) {
	displayTitle := strings.TrimSpace(title)
	if displayTitle == "" || displayTitle == "Öğretmen Mesajı" {
		displayTitle = "ÖĞRETMENDEN MESAJ VAR"
	}

	resolvedLink := strings.TrimSpace(link)
	if resolvedLink == "" && message != "" {
		if found := firstURLPattern.FindString(message); found != "" {
			resolvedLink = found
		}
	}

	cmd := exec.Command(
		"powershell.exe",
		"-STA",
		"-NoProfile",
		"-NonInteractive",
		"-WindowStyle", "Hidden",
		"-EncodedCommand", encodePowerShellUTF16LE(windowsWPFMessageScript),
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Env = append(os.Environ(),
		"LANCAST_MSG_TITLE="+displayTitle,
		"LANCAST_MSG_BODY="+message,
		"LANCAST_MSG_URL="+resolvedLink,
		"LANCAST_MSG_TIME="+time.Now().Format("15:04"),
	)

	if err := cmd.Run(); err != nil {
		// Fallback to Win32 MessageBoxW if WPF cannot run
		body := message
		if resolvedLink != "" {
			if body != "" {
				body += "\n\nBağlantı:\n" + resolvedLink
			} else {
				body = "Öğretmen bağlantı paylaştı:\n" + resolvedLink
			}
		}
		titlePtr, _ := syscall.UTF16PtrFromString(displayTitle)
		bodyPtr, _ := syscall.UTF16PtrFromString(body)
		_, _, _ = procMessageBoxW.Call(
			0,
			uintptr(unsafe.Pointer(bodyPtr)),
			uintptr(unsafe.Pointer(titlePtr)),
			mbOK|mbIconInfo|mbSystemModal|mbSetForeground|mbTopMost,
		)
	}
}
