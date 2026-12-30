using System.Windows;
using System.Windows.Media;

namespace TaskRecorder.Theme;

/// <summary>
/// Makes everything larger or smaller: the windows, and what pops up from them.
/// They all refer to these resources, whose usual values are in Styles.xaml.
/// </summary>
public static class Magnifier
{
    /// <summary>Tells the controls that paint themselves how much they are magnified, so that their pixels stay sharp.</summary>
    public static readonly DependencyProperty ScaleProperty = DependencyProperty.RegisterAttached(
        "Scale",
        typeof(double),
        typeof(Magnifier),
        new FrameworkPropertyMetadata(1.0, FrameworkPropertyMetadataOptions.Inherits | FrameworkPropertyMetadataOptions.AffectsRender)
    );

    public static double GetScale(DependencyObject element) => (double)element.GetValue(ScaleProperty);

    public static void SetScale(DependencyObject element, double value) => element.SetValue(ScaleProperty, value);

    public static void Apply(double scale)
    {
        ResourceDictionary resources = Application.Current.Resources;
        if (resources["Magnification"] is double now && now == scale)
        {
            return;
        }
        var transform = new ScaleTransform(scale, scale);
        transform.Freeze();
        resources["Magnified"] = transform;
        resources["Magnification"] = scale;
        // Letters that are fitted to the pixels only look good at the size that they were made for.
        resources["MagnifiedText"] = scale == 1 ? TextFormattingMode.Display : TextFormattingMode.Ideal;
    }
}
