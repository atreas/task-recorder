using System;
using System.Windows;
using System.Windows.Automation;
using System.Windows.Automation.Peers;
using System.Windows.Automation.Provider;

namespace TaskRecorder.Controls;

/// <summary>Tells screen readers what a control says that paints itself.</summary>
/// <param name="owner">The control.</param>
/// <param name="text">Returns what it shows.</param>
internal sealed class PaintedPeer(FrameworkElement owner, Func<string> text) : FrameworkElementAutomationPeer(owner)
{
    protected override AutomationControlType GetAutomationControlTypeCore() => AutomationControlType.Text;

    protected override string GetClassNameCore() => Owner.GetType().Name;

    protected override string GetNameCore() => text();
}

/// <summary>The same for a control that the user changes with the keyboard.</summary>
/// <param name="owner">The control. Its automation name says what it is for.</param>
/// <param name="value">Returns what it says at the moment.</param>
internal sealed class PaintedValuePeer(FrameworkElement owner, Func<string> value) : FrameworkElementAutomationPeer(owner), IValueProvider
{
    private string last = "";

    public bool IsReadOnly => true;

    public string Value => value();

    public void SetValue(string value) => throw new InvalidOperationException();

    public override object GetPattern(PatternInterface patternInterface) =>
        patternInterface == PatternInterface.Value ? this : base.GetPattern(patternInterface);

    /// <summary>Has the new value read out.</summary>
    public void Changed()
    {
        string now = value();
        RaisePropertyChangedEvent(ValuePatternIdentifiers.ValueProperty, last, now);
        last = now;
    }

    protected override AutomationControlType GetAutomationControlTypeCore() => AutomationControlType.Custom;

    protected override string GetLocalizedControlTypeCore() => "graph";

    protected override string GetClassNameCore() => Owner.GetType().Name;
}
