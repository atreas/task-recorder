using System;
using System.Windows.Controls;

namespace TaskRecorder.Views;

/// <summary>
/// Says on the graph that everything stands still at the moment that the user
/// has picked, and goes back to the present. It is only there while looking back.
/// </summary>
public partial class MomentBar : UserControl
{
    public MomentBar()
    {
        InitializeComponent();
        NowButton.Click += (_, _) => NowClicked?.Invoke(this, EventArgs.Empty);
    }

    public event EventHandler? NowClicked;

    public void Show(Moment moment)
    {
        this.SetVisible(!moment.IsNow);
        StampText.Announce(moment.IsNow ? "" : moment.Stamp);
    }
}
