using System;
using System.Globalization;
using System.Text.RegularExpressions;
using System.Threading.Tasks;
using System.Windows;
using System.Windows.Controls;
using TaskRecorder.Connection;
using TaskRecorder.Model;
using TaskRecorder.Views;

namespace TaskRecorder.Dialogs;

/// <summary>What the recorder warns about, how it starts, and whether it updates itself.</summary>
public partial class SettingsDialog : Window
{
    private readonly Status before;
    private readonly IRecorder recorder;

    public SettingsDialog(Status status, IRecorder recorder)
    {
        (before, this.recorder) = (status, recorder);
        InitializeComponent();
        Native.UseDarkTitleBar(this);
        Settings settings = status.Settings;
        WarnFree.IsChecked = settings.WarnFree;
        WarnFreeGB.Text = Text(settings.WarnFreeGB);
        WarnGrowth.IsChecked = settings.WarnGrowth;
        WarnGrowthGB.Text = Text(settings.WarnGrowthGB);
        Guard.IsChecked = settings.Guard;
        GuardGB.Text = Text(settings.GuardGB);
        NetworkMbps.Text = Text(settings.NetworkMbps);
        Autostart.IsChecked = status.Autostart;
        Updates.IsChecked = status.Updates;
        Updates.SetVisible(status.Updates != null);
        Version.Text = $"Version {status.Version}";
        Tracing.SetVisible(!status.Traced);
        TraceButton.Click += async (_, _) => await TraceAsync();
        SaveButton.Click += async (_, _) => await SaveAsync();
    }

    internal static string Text(double number) => number.ToString("0.###", CultureInfo.InvariantCulture);

    /// <summary>
    /// Reads a positive number with a decimal point or comma. "1,000" is a
    /// thousand for some people and one for others, so it is refused.
    /// </summary>
    internal static double? Number(string text)
    {
        text = text.Trim();
        return
            !Regex.IsMatch(text, @"^[1-9]\d{0,2}([.,]\d{3})+$")
            && double.TryParse(text.Replace(',', '.'), NumberStyles.AllowDecimalPoint, CultureInfo.InvariantCulture, out double number)
            && number > 0
            && !double.IsInfinity(number)
            ? number
            : null;
    }

    private static bool On(CheckBox box) => box.IsChecked == true;

    /// <summary>Returns what is in the dialog, or null if a number makes no sense.</summary>
    private Settings? Read()
    {
        Settings settings = before.Settings;
        return
            Read(WarnFreeGB, settings.WarnFreeGB) is double warnFree
            && Read(WarnGrowthGB, settings.WarnGrowthGB) is double warnGrowth
            && Read(GuardGB, settings.GuardGB) is double guard
            && Read(NetworkMbps, settings.NetworkMbps) is double network
            ? new Settings
            {
                WarnFree = On(WarnFree),
                WarnFreeGB = warnFree,
                WarnGrowth = On(WarnGrowth),
                WarnGrowthGB = warnGrowth,
                Guard = On(Guard),
                GuardGB = guard,
                NetworkMbps = network,
            }
            : null;
    }

    private double? Read(TextBox box, double now)
    {
        double? number = box.Text == Text(now) ? now : Number(box.Text); // what is shown can be rounded
        if (number == null)
        {
            Complain($"“{box.Text}” is not a clear number. Write it like 2.5 or 1000.");
            box.Focus();
            box.SelectAll();
        }
        return number;
    }

    private async Task SaveAsync()
    {
        if (Read() is not { } settings)
        {
            return;
        }
        var change = new SettingsChange
        {
            Settings = settings == before.Settings ? null : settings,
            Autostart = On(Autostart) == before.Autostart ? null : On(Autostart),
            Updates = before.Updates == null || On(Updates) == before.Updates ? null : On(Updates),
        };
        SaveButton.IsEnabled = false;
        try
        {
            if (change is not { Settings: null, Autostart: null, Updates: null })
            {
                await recorder.ChangeSettingsAsync(change);
            }
            Close();
        }
        catch (RecorderException e)
        {
            Complain(e.Message);
        }
        SaveButton.IsEnabled = true;
    }

    private async Task TraceAsync()
    {
        string explanation = TraceText.Text;
        TraceButton.IsEnabled = false;
        TraceText.Announce("Waiting for permission…");
        try
        {
            await recorder.TraceNetworkAsync();
            TraceButton.SetVisible(false);
            TraceText.Announce("The network traffic of Windows apps is recorded until the recorder next restarts.");
        }
        catch (RecorderException e)
        {
            TraceText.Text = explanation;
            Complain(e.Message);
        }
        TraceButton.IsEnabled = true;
    }

    private void Complain(string text)
    {
        Problem.SetVisible(true);
        Problem.Announce(text);
    }
}
