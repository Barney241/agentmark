(function () {
  try {
    var saved = localStorage.getItem("am-theme");
    if (saved === "light" || saved === "dark") document.documentElement.setAttribute("data-theme", saved);
  } catch (e) {}
})();
