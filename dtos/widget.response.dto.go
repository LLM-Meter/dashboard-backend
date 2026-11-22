package dtos

// WidgetResponse is the data of one dashboard widget: an overview card, a timeseries
// graph, or a top-cost-by-dimension graph.
type WidgetResponse interface {
	sealedWidget()
}
