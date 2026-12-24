using System.Collections.Generic;
using System.Linq;
using System.Windows;
using System.Windows.Input;
using TaskRecorder.Controls;
using TaskRecorder.Model;

namespace TaskRecorder.Dialogs;

/// <summary>Everything that was noticed, the newest first. The result is true if the user chose one.</summary>
public partial class IncidentsDialog : Window
{
    public IncidentsDialog(IEnumerable<Incident> incidents)
    {
        InitializeComponent();
        Native.UseDarkTitleBar(this);
        foreach (Incident incident in incidents.OrderByDescending(i => i.Start))
        {
            var button = new IncidentButton(incident);
            button.Click += (_, _) =>
            {
                Chosen = incident;
                DialogResult = true;
            };
            List.Children.Add(button);
        }
    }

    public Incident? Chosen { get; private set; }

    private void OnKey(object sender, KeyEventArgs e)
    {
        if (e.Key == Key.Escape)
        {
            Close();
        }
    }
}
