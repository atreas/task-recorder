using System;
using System.Windows.Controls;

namespace TaskRecorder.Views;

/// <summary>
/// Says right above the graph whether everything follows the present or stands
/// still at the moment that the user has picked, and goes back to the present.
/// </summary>
public partial class MomentBar : UserControl
{
    public MomentBar()
    {
        InitializeComponent();
        NowButton.Switched += (_, _) => NowClicked?.Invoke(this, EventArgs.Empty);
    }

    public event EventHandler? NowClicked;

    /// <summary>Whether there is no room for explanations, nor for anything as long as nothing is picked.</summary>
    public bool Compact { get; set; }

    public void Show(Scene scene)
    {
        bool now = scene.Moment.IsNow;
        NowButton.IsChecked = now;
        NowButton.Content = now ? "Now" : "Back to now";
        Stamp.SetVisible(!now);
        StampText.Announce(now ? "" : scene.Moment.Stamp);
        Hint.SetVisible(!Compact);
        Hint.Text = now ? "Click or drag on the graph to look back." : "Everything here shows that moment.";
        this.SetVisible(!Compact || !now);
    }
}
