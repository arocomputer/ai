//! Finds a model, checks what it supports, plans a token budget and
//! estimates what a turn costs.

mod budget;
mod catalog;
mod cost;
mod discover;

pub use budget::{TokenBudget, TokenLimits, TokenNeed};
pub use catalog::{Catalog, Filter, Model, Requirements, SOURCE, load};
pub use cost::Cost;
pub use discover::{DiscoveredModel, Discovery, discover};
