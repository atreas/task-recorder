using TaskRecorder.Model;
using Xunit;

namespace TaskRecorder.Tests;

public class IncidentTests
{
    /// <summary>The table has steps of 12 s here, which end at 12,000, 24,000 and so on.</summary>
    [Theory]
    [InlineData(1_000, 50_000, 20_000, 20_000)] // it lasted all through the step with the peak
    [InlineData(5_000, 50_000, 7_000, 24_000)] // it had only just begun
    [InlineData(5_000, 50_000, 49_000, 48_000)] // it was almost over
    [InlineData(5_000, 9_000, 7_000, 7_000)] // shorter than a step
    [InlineData(5_000, 0, 7_000, 7_000)] // it still goes on
    [InlineData(5_000, 5_000, 0, 5_000)] // it has no duration, and no peak
    public void ItIsShownWhereItWasGoingOn(long start, long end, long peak, long want)
    {
        var incident = new Incident
        {
            Start = start,
            End = end,
            Peak = peak,
        };
        Assert.Equal(want, incident.MomentIn(12_000));
    }
}
