using System.Windows;

namespace TaskRecorder.Dialogs;

/// <summary>Says that something did not work.</summary>
public partial class NoticeDialog : Window
{
    public NoticeDialog(string heading, string explanation)
    {
        InitializeComponent();
        Native.UseDarkTitleBar(this);
        (Heading.Text, Explanation.Text) = (heading, explanation);
        CloseButton.Click += (_, _) => Close();
    }
}
