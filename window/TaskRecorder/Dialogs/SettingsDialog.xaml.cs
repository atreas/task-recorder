using System.Globalization;
using System.Windows;
using System.Windows.Controls;
using TaskRecorder.Model;

namespace TaskRecorder.Dialogs;

/// <summary>What the recorder warns about, and how it starts.</summary>
public partial class SettingsDialog : Window
{
    private readonly Status status;

    public SettingsDialog(Status status)
    {
        this.status = status;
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
        Tracing.Visibility = status.Traced ? Visibility.Collapsed : Visibility.Visible;
    }

    /// <summary>What to change, or null.</summary>
    public SettingsChange? Change { get; private set; }

    /// <summary>Whether to ask Windows for permission to see the network traffic of apps.</summary>
    public bool TraceNetwork { get; private set; }

    private static string Text(double number) => number.ToString("0.#", CultureInfo.InvariantCulture);

    /// <summary>Reads a positive number. Anything else leaves things as they were.</summary>
    internal static double Number(string text, double before) =>
        double.TryParse(text.Replace(',', '.'), NumberStyles.Float, CultureInfo.InvariantCulture, out double number)
        && number > 0
        && !double.IsInfinity(number)
            ? number
            : before;

    private void OnTraceNetwork(object sender, RoutedEventArgs e)
    {
        TraceNetwork = true;
        Close();
    }

    private void OnSave(object sender, RoutedEventArgs e)
    {
        Settings before = status.Settings;
        static bool On(CheckBox box) => box.IsChecked == true;
        Change = new SettingsChange
        {
            Settings = new Settings
            {
                WarnFree = On(WarnFree),
                WarnFreeGB = Number(WarnFreeGB.Text, before.WarnFreeGB),
                WarnGrowth = On(WarnGrowth),
                WarnGrowthGB = Number(WarnGrowthGB.Text, before.WarnGrowthGB),
                Guard = On(Guard),
                GuardGB = Number(GuardGB.Text, before.GuardGB),
                NetworkMbps = Number(NetworkMbps.Text, before.NetworkMbps),
            },
            Autostart = On(Autostart) == status.Autostart ? null : On(Autostart),
        };
        Close();
    }
}
