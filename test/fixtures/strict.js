document.getElementById('strict-btn').addEventListener('click', function () {
  document.getElementById('dlg').showModal();
});
document.getElementById('dlg-btn').addEventListener('click', function () {
  document.getElementById('dlg').close();
  document.getElementById('strict-title').textContent = 'Dialog closed';
});
