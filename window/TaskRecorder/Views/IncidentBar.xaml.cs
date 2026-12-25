using System;
using System.Linq;
using System.Windows.Controls;
using TaskRecorder.Controls;
using TaskRecorder.Model;

namespace TaskRecorder.Views;

/// <summary>The moments worth a look: now, and the last times that something was out of the ordinary.</summary>
public partial class IncidentBar : UserControl
{
    private Incident[] shown = [];

    public IncidentBar()
    {
        InitializeComponent();
        NowButton.Switched += (_, _) => NowClicked?.Invoke(this, EventArgs.Empty);
        AllButton.Click += (_, _) => AllClicked?.Invoke(this, EventArgs.Empty);
        ClearButton.Click += (_, _) => Cleared?.Invoke(this, shown[0].Start);
    }

    public event EventHandler? NowClicked;

    public event EventHandler? AllClicked;

    public event EventHandler<Incident>? Chosen;

    /// <summary>The user wants to see none of them any more. It says when the newest one began.</summary>
    public event EventHandler<long>? Cleared;

    public void Show(Scene scene)
    {
        NowButton.IsChecked = scene.Moment.IsNow;
        Stamp.SetVisible(!scene.Moment.IsNow);
        StampText.Text = scene.Moment.Stamp;
        if (scene.Status != null)
        {
            Show([.. (scene.Status.Incidents ?? []).OrderByDescending(i => i.Start)]);
        }
    }

    private void Show(Incident[] incidents)
    {
        const int Most = 6; // more hardly ever fit
        const int AlwaysFit = 2;
        if (incidents.SequenceEqual(shown))
        {
            return;
        }
        shown = incidents;
        Incident? focused = Buttons.Children.OfType<IncidentButton>().FirstOrDefault(b => b.IsKeyboardFocused)?.Incident;
        Buttons.Children.Clear();
        foreach (Incident incident in incidents.Take(Most))
        {
            var button = new IncidentButton(incident);
            button.Click += (_, _) => Chosen?.Invoke(this, incident);
            Buttons.Children.Add(button);
            if (incident.Start == focused?.Start)
            {
                button.Focus();
            }
        }
        Hint.SetVisible(incidents.Length == 0);
        ClearButton.SetVisible(incidents.Length > 0);
        AllButton.SetVisible(incidents.Length > AlwaysFit);
        AllButton.Content = $"All events ({incidents.Length})";
    }
}
