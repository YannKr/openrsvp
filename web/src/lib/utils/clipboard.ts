/**
 * Copies text to the clipboard and throws if that fails. Browsers offer
 * navigator.clipboard only over https:// and on localhost, and home servers are
 * often opened over http://.
 */
export async function copyText(text: string): Promise<void> {
	if (navigator.clipboard) return navigator.clipboard.writeText(text);

	const field = document.createElement('textarea');
	field.value = text;
	field.style.position = 'fixed';
	field.style.opacity = '0';
	document.body.appendChild(field);
	field.select();
	const copied = document.execCommand('copy');
	field.remove();
	if (!copied) throw new Error('copy failed');
}
